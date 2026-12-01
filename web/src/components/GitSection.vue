<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { api, type Change, type Commit, type CommitDetail } from '../api'
import { store, refreshGit, notify, errorMessage, selectFile, letterOf, baseName } from '../store'
import CodeEditor from './CodeEditor.vue'
import DiffView from './DiffView.vue'

type Tab = 'version' | 'history' | 'commit'
const tab = ref<Tab>('version')
const tabs: { key: Tab; label: string }[] = [
  { key: 'version', label: '版本' },
  { key: 'history', label: '历史' },
  { key: 'commit', label: '提交' },
]

// ---- commits: only those touching the open file (all commits when none is open)

const fileLog = ref<Commit[]>([])
const logError = ref('')
const commits = computed<Commit[]>(() => (store.selected ? fileLog.value : store.commits))

async function loadFileLog() {
  logError.value = ''
  if (!store.selected) {
    fileLog.value = []
    return
  }
  try {
    fileLog.value = await api.log(100, store.selected)
  } catch (e) {
    fileLog.value = []
    logError.value = errorMessage(e)
  }
}

watch([() => store.selected, () => store.gitVersion], loadFileLog, { immediate: true })

// ---- version: the selected file at HEAD or a chosen commit -------------------

const rev = ref('HEAD')
const viewMode = ref<'content' | 'diff'>('content')
const revs = ref<Record<string, boolean>>({})
const shown = ref({ exists: false, content: '' })
const diffText = ref('')
const versionError = ref('')

function enabled(key: string): boolean {
  return revs.value[key] === true
}

async function loadVersion() {
  versionError.value = ''
  const p = store.selected
  if (!p) {
    revs.value = {}
    shown.value = { exists: false, content: '' }
    diffText.value = ''
    return
  }
  try {
    revs.value = await api.revs(p)
    const r = await api.show(rev.value, p)
    shown.value = { exists: r.exists, content: r.content ?? '' }
    diffText.value =
      r.exists && viewMode.value === 'diff' ? (await api.diffRevWorktree(rev.value, p)).diff : ''
  } catch (e) {
    versionError.value = errorMessage(e)
  }
}

watch(
  [() => store.selected, () => store.gitVersion, () => store.fileVersion, rev, viewMode],
  () => loadVersion(),
  { immediate: true },
)

// A different file resets the version picker to HEAD.
watch(
  () => store.selected,
  () => {
    rev.value = 'HEAD'
  },
)

// ---- history: commit list and per-commit detail ---------------------------------

const detail = ref<CommitDetail | null>(null)
const detailDiff = ref('')
const fileFilter = ref('')

// With a file open, the detail is that file's change in the commit; otherwise the whole commit.
async function openCommit(hash: string) {
  fileFilter.value = ''
  try {
    detail.value = await api.commitDetail(hash, store.selected)
    detailDiff.value = detail.value.diff
  } catch (e) {
    notify(errorMessage(e))
  }
}

watch(
  () => store.selected,
  () => {
    if (detail.value) void openCommit(detail.value.hash)
  },
)

async function pickFile(path: string) {
  if (!detail.value) return
  if (fileFilter.value === path) {
    fileFilter.value = ''
    detailDiff.value = detail.value.diff
    return
  }
  fileFilter.value = path
  try {
    detailDiff.value = (await api.diffCommit(detail.value.hash, path)).diff
  } catch (e) {
    notify(errorMessage(e))
  }
}

// ---- commit: stage files and commit ----------------------------------------------

const message = ref('')

function isStaged(c: Change): boolean {
  return c.index !== ' ' && c.index !== '?'
}

const stagedCount = computed(() => store.changes.filter(isStaged).length)

async function toggleStage(c: Change) {
  try {
    await api.stage(isStaged(c) ? 'unstage' : 'stage', [c.path])
    await refreshGit()
  } catch (e) {
    notify(errorMessage(e))
  }
}

async function doCommit() {
  const msg = message.value.trim()
  if (!msg || stagedCount.value === 0) return
  try {
    await api.commit(msg)
    message.value = ''
    notify('已提交', 'info')
    await refreshGit()
  } catch (e) {
    notify(errorMessage(e))
  }
}
</script>

<template>
  <div class="git-section">
    <div class="side-tabs">
      <button v-for="t in tabs" :key="t.key" :class="{ active: tab === t.key }" @click="tab = t.key">
        {{ t.label }}
      </button>
    </div>

    <!-- version -->
    <div v-if="tab === 'version'" class="side-body">
      <div class="row">
        <select v-model="rev">
          <option value="HEAD" :disabled="!enabled('HEAD')">HEAD（最新提交）</option>
          <option v-for="c in commits" :key="c.hash" :value="c.hash" :disabled="!enabled(c.hash)">
            {{ c.short }} {{ c.subject }}
          </option>
        </select>
      </div>
      <div class="row">
        <div class="seg">
          <button :class="{ active: viewMode === 'content' }" @click="viewMode = 'content'">内容</button>
          <button :class="{ active: viewMode === 'diff' }" @click="viewMode = 'diff'">与工作区比较</button>
        </div>
      </div>
      <p v-if="!store.selected" class="muted pad">请先在左侧选择文件</p>
      <p v-else-if="versionError" class="error pad">{{ versionError }}</p>
      <p v-else-if="!shown.exists" class="muted pad">所选版本中不存在此文件</p>
      <DiffView v-else-if="viewMode === 'diff'" :diff="diffText" />
      <CodeEditor
        v-else
        :model-value="shown.content"
        :path="store.selected"
        :readonly="true"
        :dark="store.dark"
      />
    </div>

    <!-- history -->
    <div v-else-if="tab === 'history'" class="side-body">
      <p class="muted hint">
        {{ store.selected ? `仅显示与 ${baseName(store.selected)} 相关的提交` : '全部提交（打开文件后只显示相关提交）' }}
      </p>
      <p v-if="logError" class="error pad">{{ logError }}</p>
      <div class="commit-list">
        <div
          v-for="c in commits"
          :key="c.hash"
          class="commit"
          :class="{ active: detail?.hash === c.hash }"
          :title="c.hash"
          @click="openCommit(c.hash)"
        >
          <span class="hash">{{ c.short }}</span>
          <span class="subject">{{ c.subject }}</span>
          <small class="muted">{{ c.author }} · {{ c.date }}</small>
        </div>
        <p v-if="!commits.length" class="muted pad">
          {{ store.selected ? '该文件没有提交历史（可能是新文件）' : '暂无提交' }}
        </p>
      </div>
      <div v-if="detail" class="commit-detail">
        <div class="detail-head">
          <b>{{ detail.subject }}</b>
          <small class="muted">{{ detail.short }} · {{ detail.author }} · {{ detail.date }}</small>
          <pre v-if="detail.body" class="body">{{ detail.body }}</pre>
        </div>
        <div v-if="!store.selected" class="files">
          <div
            v-for="f in detail.files"
            :key="f.path"
            class="file"
            :class="{ active: fileFilter === f.path }"
            :title="f.path"
            @click="pickFile(f.path)"
          >
            <span class="code">{{ f.status }}</span> {{ f.path }}
          </div>
        </div>
        <p v-else-if="!detail.files.length" class="muted pad">此提交未改动 {{ baseName(store.selected) }}</p>
        <DiffView :diff="detailDiff" />
      </div>
    </div>

    <!-- commit -->
    <div v-else class="side-body">
      <h4 class="pad-x">暂存区（{{ stagedCount }}）</h4>
      <div v-for="c in store.changes" :key="c.path" class="change">
        <input
          type="checkbox"
          :checked="isStaged(c)"
          :title="isStaged(c) ? '取消暂存' : '暂存'"
          @change="toggleStage(c)"
        />
        <span class="code">{{ letterOf(c) }}</span>
        <span class="path" :title="c.path" @click="selectFile(c.path)">{{ c.path }}</span>
      </div>
      <p v-if="!store.changes.length" class="muted pad">工作区干净</p>
      <div class="commit-form">
        <textarea v-model="message" rows="3" placeholder="提交信息" />
        <button :disabled="!stagedCount || !message.trim()" @click="doCommit">
          提交（{{ stagedCount }} 个已暂存）
        </button>
      </div>
    </div>
  </div>
</template>

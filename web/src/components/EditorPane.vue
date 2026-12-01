<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { api, type FileContent } from '../api'
import { store, setDirty, notify, errorMessage, refreshGit } from '../store'
import { finder, clearJump, navHist, goBack, goForward, type Jump } from '../search'
import CodeEditor from './CodeEditor.vue'
import LspStatus from './LspStatus.vue'
import { checkLang, lspStatus } from '../lsp/status'
const lspRoot = ref<string | null>(null)
import { langForPath } from '../lsp/lang'

// Centre pane: always shows the workspace copy of the selected file.
const original = ref('')
const content = ref('')
const loaded = ref(false)
const error = ref('')
const dirty = ref(false)

// The pending jump, only while it belongs to the open file.
const pendingJump = computed<Jump | null>(() =>
  finder.jump && finder.jump.path === store.selected ? finder.jump : null,
)

function onJumped(seq: number) {
  clearJump(seq)
}

function recomputeDirty() {
  dirty.value = loaded.value && content.value !== original.value
  setDirty(dirty.value)
}

async function load(p: string) {
  loaded.value = false
  error.value = ''
  original.value = ''
  content.value = ''
  store.liveContent = ''
  if (!p) return
  try {
    const f: FileContent = await api.readFile(p)
    original.value = f.content
    content.value = f.content
    store.liveContent = f.content
    loaded.value = true
  } catch (e) {
    error.value = errorMessage(e)
  }
  recomputeDirty()
}

function onEdit(v: string) {
  content.value = v
  store.liveContent = v
  recomputeDirty()
}

async function save() {
  if (!dirty.value || !store.selected) return
  const text = content.value
  try {
    await api.saveFile(store.selected, text)
    original.value = text
    recomputeDirty()
    notify('已保存', 'info')
    await refreshGit()
  } catch (e) {
    notify(errorMessage(e))
  }
}

watch(
  () => store.selected,
  (p) => {
    load(p)
    // Check the language server once when a file of a known language opens. The editor
    // waits for the workspace root from that check before it attaches the server.
    const info = p ? langForPath(p) : null
    lspRoot.value = null
    if (info) {
      void checkLang(info.key, p).then(() => {
        if (store.selected === p) lspRoot.value = lspStatus.root
      })
    } else {
      lspStatus.lang = ''
    }
    // A jump left over from another file must not fire when this file opens later.
    if (finder.jump && finder.jump.path !== p) finder.jump = null
  },
  { immediate: true },
)
watch(
  () => store.fileVersion,
  () => load(store.selected),
)

// Unsaved-edit guard: a window close or reload also warns.
function beforeUnload(e: BeforeUnloadEvent) {
  if (store.dirty) e.preventDefault()
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
</script>

<template>
  <div class="editor">
    <LspStatus />
    <div class="toolbar">
      <!-- Back and forward sit before the file name, as in Finder. mousedown.prevent keeps
           the keyboard focus in the editor when a button is pressed. -->
      <button
        class="icon-btn"
        :disabled="!navHist.canBack"
        title="后退（Ctrl+-）"
        aria-label="后退"
        @mousedown.prevent
        @click="goBack"
      >
        <svg viewBox="0 0 16 16"><path d="M9.5 4 5.5 8l4 4" /></svg>
      </button>
      <button
        class="icon-btn"
        :disabled="!navHist.canForward"
        title="前进（Ctrl+=）"
        aria-label="前进"
        @mousedown.prevent
        @click="goForward"
      >
        <svg viewBox="0 0 16 16"><path d="M6.5 4l4 4-4 4" /></svg>
      </button>
      <div class="name-wrap">
        <span class="filepath" :title="store.selected">{{ store.selected || '未选择文件' }}</span>
        <!-- Red dot right after the file name: unsaved edits. It disappears after a save. -->
        <span v-if="dirty" class="dirty-dot" title="未保存" aria-label="未保存" />
      </div>
      <button class="icon-btn" :disabled="!dirty" title="保存（⌘S）" aria-label="保存" @click="save">
        <svg viewBox="0 0 16 16">
          <path d="M3 2.5h8.5L13.5 4.5V13a.5.5 0 0 1-.5.5H3a.5.5 0 0 1-.5-.5V3A.5.5 0 0 1 3 2.5z" />
          <path d="M5 2.5v3.5h5V2.5M5 13.5V9.5h6v4" />
        </svg>
      </button>
    </div>
    <div v-if="!store.selected" class="empty muted">从左侧选择文件，或在文件上右键操作</div>
    <div v-else-if="error" class="empty muted pad">
      <p>无法打开：{{ error }}</p>
      <p>该文件在工作区中可能已被删除。可在右侧「Git → 版本」中查看它的历史内容，或右键「回退修改」。</p>
    </div>
    <CodeEditor
      v-else-if="loaded"
      :key="`${store.selected}|${lspRoot ?? 'pending'}`"
      :model-value="content"
      :path="store.selected"
      :dark="store.dark"
      :lsp="true"
      :lsp-root="lspRoot"
      :jump="pendingJump"
      @update:model-value="onEdit"
      @save="save"
      @jumped="onJumped"
    />
  </div>
</template>

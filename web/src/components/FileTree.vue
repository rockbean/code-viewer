<script setup lang="ts">
import { ref, computed, watch, onMounted, nextTick } from 'vue'
import { api, type TreeEntry } from '../api'
import {
  store,
  letterOf,
  changeFor,
  dirChanged,
  missingChildren,
  joinPath,
  selectFile,
  openMenu,
  errorMessage,
} from '../store'
import { rename, trash, revert } from '../actions'

// Recursive: a folder renders another FileTree for its children (loaded on expand).
const props = withDefaults(defineProps<{ path: string; depth?: number }>(), { depth: 0 })

interface Row {
  name: string
  path: string
  isDir: boolean
  ghost: boolean // exists in git (deleted in the worktree), not on disk
}

const entries = ref<TreeEntry[]>([])
const expanded = ref<Record<string, boolean>>({})
const error = ref('')

async function load() {
  try {
    entries.value = await api.tree(props.path)
    error.value = ''
  } catch (e) {
    entries.value = []
    // A folder that exists only as a deletion in git shows its ghosts, not an error.
    error.value = missingChildren(props.path).length ? '' : errorMessage(e)
  }
}

const rows = computed<Row[]>(() => {
  const real: Row[] = entries.value.map((e) => ({ name: e.name, path: e.path, isDir: e.isDir, ghost: false }))
  const names = new Set(real.map((r) => r.name))
  const ghosts: Row[] = missingChildren(props.path)
    .filter((g) => !names.has(g.name))
    .map((g) => ({ name: g.name, path: joinPath(props.path, g.name), isDir: g.isDir, ghost: true }))
  return [...real, ...ghosts].sort((a, b) => {
    if (a.isDir !== b.isDir) return a.isDir ? -1 : 1
    return a.name.toLowerCase().localeCompare(b.name.toLowerCase())
  })
})

function badge(r: Row): string {
  if (r.ghost) return 'D'
  if (r.isDir) return ''
  const c = changeFor(r.path)
  return c ? letterOf(c) : ''
}

function onClick(r: Row) {
  // A user click ends any pending reveal, so it cannot re-open folders later.
  store.revealDir = ''
  store.cursor = { path: r.path, isDir: r.isDir, ghost: r.ghost }
  if (r.isDir) {
    expanded.value[r.path] = !expanded.value[r.path]
    if (!r.ghost) store.selectedDir = r.path
  } else {
    selectFile(r.path)
  }
}

// Reveal works level by level. Each FileTree expands the folders on the way to the
// target that it can see. The target stays pending until its own row appears, so a
// child tree that loads later can still finish the job.
function applyReveal() {
  const target = store.revealDir
  if (!target) return
  let found = false
  for (const r of rows.value) {
    if (!r.isDir || r.ghost) continue
    if (target === r.path) {
      found = true
      expanded.value[r.path] = true
    } else if (target.startsWith(r.path + '/')) {
      expanded.value[r.path] = true
    }
  }
  if (found) {
    store.revealDir = ''
    void nextTick(() => {
      document.querySelector(`[data-path="${CSS.escape(target)}"]`)?.scrollIntoView({ block: 'center' })
    })
  }
}

watch([rows, () => store.revealSeq], applyReveal)
watch(() => store.treeVersion, load)
onMounted(load)
</script>

<template>
  <ul class="tree">
    <li v-for="r in rows" :key="r.path">
      <div
        class="node"
        :class="{
          dir: r.isDir,
          ghost: r.ghost,
          active: !r.isDir && store.selected === r.path,
          cursor: store.cursor?.path === r.path,
          'sel-dir': r.isDir && store.selectedDir === r.path,
        }"
        :style="{ paddingLeft: depth * 14 + 10 + 'px' }"
        :title="r.path"
        :data-path="r.path"
        @click="onClick(r)"
        @contextmenu.prevent="openMenu($event, r.path, r.isDir, r.ghost)"
      >
        <span class="twist">{{ r.isDir ? (expanded[r.path] ? '▾' : '▸') : '' }}</span>
        <span class="name">{{ r.name }}</span>
        <span v-if="r.isDir && dirChanged(r.path)" class="dot" />
        <span v-if="badge(r)" class="gs" :class="'s-' + badge(r)">{{ badge(r) }}</span>
        <!-- Row buttons are hidden until hover or selection, and stay out of the Tab order. -->
        <span class="row-actions">
          <button
            v-if="!r.ghost"
            type="button"
            class="row-btn"
            tabindex="-1"
            aria-label="重命名"
            @click.stop="rename(r.path)"
          >
            <svg viewBox="0 0 16 16"><path d="M10.5 2.5l3 3L6 13H3v-3z" /></svg>
          </button>
          <button
            v-if="store.repo?.isGit"
            type="button"
            class="row-btn"
            tabindex="-1"
            aria-label="回退"
            @click.stop="revert(r.path)"
          >
            <svg viewBox="0 0 16 16"><path d="M4.5 6H10a3.5 3.5 0 0 1 0 7H6.5M7 3.5 4.5 6 7 8.5" /></svg>
          </button>
          <button
            v-if="!r.ghost"
            type="button"
            class="row-btn danger"
            tabindex="-1"
            aria-label="删除"
            @click.stop="trash(r.path)"
          >
            <svg viewBox="0 0 16 16"><path d="M3 4.5h10M6.5 4.5V3h3v1.5M4.5 4.5l.7 8.5h5.6l.7-8.5" /></svg>
          </button>
        </span>
      </div>
      <FileTree v-if="r.isDir && expanded[r.path]" :path="r.path" :depth="depth + 1" />
    </li>
    <li v-if="error" class="error">{{ error }}</li>
  </ul>
</template>

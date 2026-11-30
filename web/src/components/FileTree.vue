<script setup lang="ts">
import { ref, computed, onMounted, watch } from 'vue'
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
  if (r.isDir) expanded.value[r.path] = !expanded.value[r.path]
  else selectFile(r.path)
}

watch(() => store.treeVersion, load)
onMounted(load)
</script>

<template>
  <ul class="tree">
    <li v-for="r in rows" :key="r.path">
      <div
        class="node"
        :class="{ dir: r.isDir, ghost: r.ghost, active: !r.isDir && store.selected === r.path }"
        :style="{ paddingLeft: depth * 14 + 10 + 'px' }"
        :title="r.path"
        @click="onClick(r)"
        @contextmenu.prevent="openMenu($event, r.path, r.isDir, r.ghost)"
      >
        <span class="twist">{{ r.isDir ? (expanded[r.path] ? '▾' : '▸') : '' }}</span>
        <span class="name">{{ r.name }}</span>
        <span v-if="r.isDir && dirChanged(r.path)" class="dot" title="目录内有变更" />
        <span v-if="badge(r)" class="gs" :class="'s-' + badge(r)">{{ badge(r) }}</span>
      </div>
      <FileTree v-if="r.isDir && expanded[r.path]" :path="r.path" :depth="depth + 1" />
    </li>
    <li v-if="error" class="error">{{ error }}</li>
  </ul>
</template>

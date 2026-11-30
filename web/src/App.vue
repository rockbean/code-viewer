<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, watch } from 'vue'
import FileTree from './components/FileTree.vue'
import EditorPane from './components/EditorPane.vue'
import SidePanel from './components/SidePanel.vue'
import ContextMenu from './components/ContextMenu.vue'
import {
  store,
  applyTheme,
  toggleTheme,
  toggleSide,
  toggleMd,
  toggleGit,
  refreshTree,
  loadRepo,
  isMarkdown,
} from './store'
import { openRepo } from './actions'

const DEFAULT_W = 380
const MIN_W = 240
const dragging = { value: false }

const repoName = computed(() => store.repo?.root.split('/').pop() ?? '')
const sideStyle = computed(() => ({ width: store.sideWidth + 'px' }))

// Opening a panel while the side bar is folded also unfolds it.
function openPanel(toggle: () => void) {
  if (store.sideCollapsed) toggleSide()
  toggle()
}

// The right panel may be at most 70% of the window, and at least MIN_W.
function clampW(w: number): number {
  const max = Math.max(MIN_W, Math.floor(window.innerWidth * 0.7))
  return Math.min(max, Math.max(MIN_W, Math.round(w)))
}

function saveW() {
  localStorage.setItem('cv-side-w', String(store.sideWidth))
}

// Drag the left edge: the panel grows as the pointer moves left.
let drag: { x: number; w: number } | null = null

function onDown(e: PointerEvent) {
  drag = { x: e.clientX, w: store.sideWidth }
  dragging.value = true
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  document.body.style.userSelect = 'none'
}

function onMove(e: PointerEvent) {
  if (!drag) return
  store.sideWidth = clampW(drag.w + (drag.x - e.clientX))
}

function onUp() {
  if (!drag) return
  drag = null
  dragging.value = false
  document.body.style.userSelect = ''
  saveW()
}

// Double-click the edge to restore the default width.
function resetW() {
  store.sideWidth = DEFAULT_W
  saveW()
}

function onResize() {
  store.sideWidth = clampW(store.sideWidth)
}

onMounted(() => {
  applyTheme()
  loadRepo()
  window.addEventListener('resize', onResize)
})

onBeforeUnmount(() => window.removeEventListener('resize', onResize))

watch(
  () => store.dark,
  () => applyTheme(),
)
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="repo">
        <b>{{ repoName || '未打开仓库' }}</b>
        <span class="muted" :title="store.repo?.root">{{ store.repo?.root }}</span>
        <span v-if="store.repo?.branch" class="badge">⎇ {{ store.repo.branch }}</span>
      </div>
      <div class="top-actions">
        <button class="icon-btn" title="打开目录" aria-label="打开目录" @click="openRepo">
          <svg viewBox="0 0 16 16"><path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.8l1.4 1.5h4.8A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z" /></svg>
        </button>
        <button class="icon-btn" title="刷新" aria-label="刷新" @click="refreshTree">
          <svg viewBox="0 0 16 16"><path d="M13 8a5 5 0 1 1-1.5-3.6M13 3v3h-3" /></svg>
        </button>
        <button
          class="icon-btn"
          :title="store.dark ? '切换到浅色' : '切换到深色'"
          :aria-label="store.dark ? '切换到浅色' : '切换到深色'"
          @click="toggleTheme"
        >
          <svg v-if="store.dark" viewBox="0 0 16 16">
            <circle cx="8" cy="8" r="3" />
            <path d="M8 1.5v1.5M8 13v1.5M1.5 8H3M13 8h1.5M3.3 3.3l1 1M11.7 11.7l1 1M3.3 12.7l1-1M11.7 4.3l1-1" />
          </svg>
          <svg v-else viewBox="0 0 16 16"><path d="M13.5 9.5A5.5 5.5 0 0 1 6.5 2.5a5.5 5.5 0 1 0 7 7z" /></svg>
        </button>
        <span class="sep" />
        <button
          class="icon-btn"
          :class="{ on: store.mdOn }"
          :disabled="!isMarkdown(store.selected)"
          title="Markdown 渲染（仅 Markdown 文件可用）"
          aria-label="Markdown 渲染"
          @click="openPanel(toggleMd)"
        >
          <svg viewBox="0 0 16 16"><rect x="2" y="3.5" width="12" height="9" rx="1.5" /><path d="M4.5 10V6l1.8 2.2L8.1 6v4M10.8 6v4M9.4 8.8l1.4 1.4 1.4-1.4" /></svg>
        </button>
        <button
          class="icon-btn"
          :class="{ on: store.gitOn }"
          title="Git"
          aria-label="Git"
          @click="openPanel(toggleGit)"
        >
          <svg viewBox="0 0 16 16"><circle cx="4" cy="3.5" r="1.5" /><circle cx="4" cy="12.5" r="1.5" /><circle cx="12" cy="5.5" r="1.5" /><path d="M4 5v6M12 7c0 2.5-2.5 3-8 3.5" /></svg>
        </button>
        <span class="sep" />
        <button
          class="icon-btn"
          :class="{ on: !store.sideCollapsed }"
          :title="store.sideCollapsed ? '展开右边栏' : '折叠右边栏'"
          :aria-label="store.sideCollapsed ? '展开右边栏' : '折叠右边栏'"
          @click="toggleSide"
        >
          <svg viewBox="0 0 16 16">
            <rect x="2" y="3" width="12" height="10" rx="1.5" />
            <rect x="9.5" y="3" width="4.5" height="10" fill="currentColor" stroke="none" />
          </svg>
        </button>
      </div>
    </header>

    <div class="layout">
      <aside class="sidebar">
        <div class="sidebar-head"><span>文件</span></div>
        <FileTree path="" :depth="0" />
      </aside>

      <main class="main">
        <EditorPane />
      </main>

      <aside v-if="!store.sideCollapsed" class="side" :class="{ dragging }" :style="sideStyle">
        <div
          class="side-resizer"
          title="拖拽调整宽度，双击恢复默认"
          @pointerdown="onDown"
          @pointermove="onMove"
          @pointerup="onUp"
          @pointercancel="onUp"
          @dblclick="resetW"
        />
        <SidePanel />
      </aside>
    </div>

    <ContextMenu />
    <div v-if="store.notice" class="notice">{{ store.notice }}</div>
  </div>
</template>

<style scoped>
.side {
  position: relative;
  transition: width 0.15s ease;
}
.side.dragging {
  transition: none;
}
.side-resizer {
  position: absolute;
  left: -3px;
  top: 0;
  bottom: 0;
  width: 6px;
  cursor: col-resize;
  z-index: 5;
}
.side-resizer:hover {
  background: var(--accent);
  opacity: 0.35;
}
</style>

<script setup lang="ts">
import { ref, computed, onMounted, onUnmounted, watch, nextTick } from 'vue'
import FileTree from './components/FileTree.vue'
import EditorPane from './components/EditorPane.vue'
import SidePanel from './components/SidePanel.vue'
import SearchPanel from './components/SearchPanel.vue'
import ResultsDrawer from './components/ResultsDrawer.vue'
import RefPanel from './components/RefPanel.vue'
import QuickOpen from './components/QuickOpen.vue'
import { openQuickOpen } from './quickopen'
import ContextMenu from './components/ContextMenu.vue'
import {
  store,
  applyTheme,
  toggleTheme,
  toggleLeft,
  toggleSide,
  toggleMd,
  toggleGit,
  refreshTree,
  loadRepo,
  isMarkdown,
  type NoticeKind,
  dismissNotice,
} from './store'
import { openRepo, newFile, newDir, rename, trash } from './actions'
import { finder, step } from './search'
import { refPanel, placeNearAnchor } from './lsp/nav'

const DEFAULT_W = 380
const MIN_W = 240
const LEFT_MIN = 180
const LEFT_DEFAULT = 280

const rDragging = ref(false)
const lDragging = ref(false)

const repoName = computed(() => store.repo?.root.split('/').pop() ?? '')
const sideStyle = computed(() => ({ width: store.sideWidth + 'px' }))
const dirLabel = computed(() => store.selectedDir || '根目录')

// The notice reads as a summary (bold, before the first full-width colon) and a detail.
const noticeHead = computed(() => {
  const m = store.notice
  const i = m.indexOf('：')
  return i >= 0 ? m.slice(0, i) : m
})
const noticeTail = computed(() => {
  const m = store.notice
  const i = m.indexOf('：')
  return i >= 0 ? m.slice(i + 1) : ''
})
const noticeKind = computed<NoticeKind>(() => store.noticeKind)

// Notices from navigation are placed by the same rule as the reference panel. Other
// notices keep the centred position.
const noticeEl = ref<HTMLElement | null>(null)
const noticeStyle = ref<Record<string, string>>({})
watch(
  () => [store.notice, store.noticeAnchored, refPanel.anchor] as const,
  async () => {
    await nextTick()
    const a = refPanel.anchor
    const el = noticeEl.value
    const host = el?.offsetParent as HTMLElement | null | undefined
    if (!a || !el || !host || !store.noticeAnchored) {
      noticeStyle.value = {}
      return
    }
    const p = placeNearAnchor(a, host, el.offsetWidth, el.offsetHeight)
    noticeStyle.value = { top: `${p.top}px`, left: `${p.left}px`, transform: 'none' }
  },
  { immediate: true },
)

// Opening a panel while the side bar is folded also unfolds it.
function openPanel(toggle: () => void) {
  if (store.sideCollapsed) toggleSide()
  toggle()
}

// ---- left sidebar view: files or project search -------------------------------

function openSearch() {
  if (store.leftCollapsed) toggleLeft()
  finder.view = 'search'
  void nextTick(() => document.querySelector<HTMLInputElement>('.search-input')?.focus())
}

function toggleLeftView() {
  if (finder.view === 'files') openSearch()
  else finder.view = 'files'
}

// ---- right panel ----------------------------------------------------------------

// The right panel may be at most 70% of the window, and at least MIN_W.
function clampW(w: number): number {
  const max = Math.max(MIN_W, Math.floor(window.innerWidth * 0.7))
  return Math.min(max, Math.max(MIN_W, Math.round(w)))
}

// Drag the left edge: the panel grows as the pointer moves left.
let rdrag: { x: number; w: number } | null = null

function onRDown(e: PointerEvent) {
  rdrag = { x: e.clientX, w: store.sideWidth }
  rDragging.value = true
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  document.body.style.userSelect = 'none'
}

function onRMove(e: PointerEvent) {
  if (!rdrag) return
  store.sideWidth = clampW(rdrag.w + (rdrag.x - e.clientX))
}

function onRUp() {
  if (!rdrag) return
  rdrag = null
  rDragging.value = false
  document.body.style.userSelect = ''
  localStorage.setItem('cv-side-w', String(store.sideWidth))
}

function resetRW() {
  store.sideWidth = DEFAULT_W
  localStorage.setItem('cv-side-w', String(store.sideWidth))
}

// ---- left file tree -------------------------------------------------------------

// The file tree may be at most 50% of the window, and at least LEFT_MIN.
function clampL(w: number): number {
  const max = Math.max(LEFT_MIN, Math.floor(window.innerWidth * 0.5))
  return Math.min(max, Math.max(LEFT_MIN, Math.round(w)))
}

let ldrag: { x: number; w: number } | null = null

function onLDown(e: PointerEvent) {
  ldrag = { x: e.clientX, w: store.leftWidth }
  lDragging.value = true
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  document.body.style.userSelect = 'none'
}

function onLMove(e: PointerEvent) {
  if (!ldrag) return
  store.leftWidth = clampL(ldrag.w + (e.clientX - ldrag.x))
}

function onLUp() {
  if (!ldrag) return
  ldrag = null
  lDragging.value = false
  document.body.style.userSelect = ''
  localStorage.setItem('cv-left-w', String(store.leftWidth))
}

function resetLW() {
  store.leftWidth = LEFT_DEFAULT
  localStorage.setItem('cv-left-w', String(store.leftWidth))
}

// Keys work only while the file tree has focus, never while typing in the editor.
// F2 renames the cursor row, Delete or Backspace moves it to the trash.
function onTreeKey(e: KeyboardEvent) {
  const t = e.target as HTMLElement
  if (t.closest('input, textarea, [contenteditable]')) return
  const c = store.cursor
  if (!c || c.ghost) return
  if (e.key === 'F2') {
    e.preventDefault()
    void rename(c.path)
  } else if (e.key === 'Delete' || e.key === 'Backspace') {
    e.preventDefault()
    void trash(c.path)
  }
}

// ---- window-level keys ----------------------------------------------------------

// F3 and Shift+F3 move between project-search hits. Cmd/Ctrl+Shift+F opens project search.
function onGlobalKey(e: KeyboardEvent) {
  // Esc closes a visible notice first. Other panels handle their own Escape.
  if (e.key === 'Escape' && store.notice) {
    dismissNotice()
    return
  }
  if (e.key === 'F3') {
    e.preventDefault()
    step(e.shiftKey ? -1 : 1)
    return
  }
  if ((e.metaKey || e.ctrlKey) && !e.shiftKey && e.key.toLowerCase() === 'p') {
    e.preventDefault()
    openQuickOpen()
    return
  }
  if ((e.metaKey || e.ctrlKey) && e.shiftKey && e.key.toLowerCase() === 'f') {
    e.preventDefault()
    openSearch()
  }
}

// ---- window --------------------------------------------------------------------

function onResize() {
  store.sideWidth = clampW(store.sideWidth)
  store.leftWidth = clampL(store.leftWidth)
}

onMounted(() => {
  applyTheme()
  loadRepo()
  window.addEventListener('resize', onResize)
  window.addEventListener('keydown', onGlobalKey)
})

onUnmounted(() => {
  window.removeEventListener('resize', onResize)
  window.removeEventListener('keydown', onGlobalKey)
})

watch(
  () => store.dark,
  () => applyTheme(),
)
</script>

<template>
  <div class="app">
    <header class="topbar">
      <div class="left-group">
        <button
          class="icon-btn"
          :class="{ on: !store.leftCollapsed }"
          :title="store.leftCollapsed ? '展开左边栏' : '折叠左边栏'"
          :aria-label="store.leftCollapsed ? '展开左边栏' : '折叠左边栏'"
          @click="toggleLeft"
        >
          <svg viewBox="0 0 16 16">
            <rect x="2" y="3" width="12" height="10" rx="1.5" />
            <rect x="2" y="3" width="4.5" height="10" fill="currentColor" stroke="none" />
          </svg>
        </button>
        <div class="repo">
          <b>{{ repoName || '未打开仓库' }}</b>
          <span class="muted" :title="store.repo?.root">{{ store.repo?.root }}</span>
          <span v-if="store.repo?.isGit && store.repo?.branch" class="badge">⎇ {{ store.repo.branch }}</span>
        </div>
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
          :class="{ on: store.gitOn && store.repo?.isGit }"
          :disabled="!store.repo?.isGit"
          :title="store.repo?.isGit ? 'Git' : '此目录不是 git 仓库（Git 功能已关闭）'"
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
      <aside
        v-if="!store.leftCollapsed"
        class="sidebar"
        tabindex="0"
        :class="{ dragging: lDragging }"
        :style="{ width: store.leftWidth + 'px' }"
        @keydown="onTreeKey"
      >
        <div class="sidebar-head">
          <span>{{ finder.view === 'files' ? '文件' : '搜索' }}</span>
          <div class="head-actions">
            <template v-if="finder.view === 'files'">
              <button
                class="icon-btn"
                :title="`新建文件（位置：${dirLabel}）`"
                aria-label="新建文件"
                @click="newFile(store.selectedDir)"
              >
                <svg viewBox="0 0 16 16"><path d="M4 2.5h5.5L12 5v8.5H4zM9.5 2.5V5H12M8 7.5v4M6 9.5h4" /></svg>
              </button>
              <button
                class="icon-btn"
                :title="`新建文件夹（位置：${dirLabel}）`"
                aria-label="新建文件夹"
                @click="newDir(store.selectedDir)"
              >
                <svg viewBox="0 0 16 16"><path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.8l1.4 1.5h4.8A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5zM8 7v4M6 9h4" /></svg>
              </button>
            </template>
            <button
            <button
              class="icon-btn"
              title="按文件名打开（Cmd+P）"
              aria-label="按文件名打开"
              @click="openQuickOpen"
            >
              <svg viewBox="0 0 16 16"><path d="M9.5 2.5H4.5a1 1 0 0 0-1 1v9a1 1 0 0 0 1 1h7a1 1 0 0 0 1-1V6zM9.5 2.5V6h3.5M6.5 9.5l1.5 1.5 2.5-3" /></svg>
            </button>
            <button
              class="icon-btn"
              :class="{ on: finder.view === 'search' }"
              :title="finder.view === 'files' ? '项目内搜索（Cmd+Shift+F）' : '返回文件树'"
              :aria-label="finder.view === 'files' ? '项目内搜索' : '返回文件树'"
              @click="toggleLeftView"
            >
              <svg v-if="finder.view === 'files'" viewBox="0 0 16 16"><circle cx="7" cy="7" r="4.5" /><path d="M10.5 10.5 14 14" /></svg>
              <svg v-else viewBox="0 0 16 16"><path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.8l1.4 1.5h4.8A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z" /></svg>
            </button>
          </div>
        </div>
        <div v-if="finder.view === 'files'" class="tree-scroll">
          <FileTree path="" :depth="0" />
        </div>
        <SearchPanel v-else />
        <div
          class="left-resizer"
          title="拖拽调整宽度，双击恢复默认"
          @pointerdown="onLDown"
          @pointermove="onLMove"
          @pointerup="onLUp"
          @pointercancel="onLUp"
          @dblclick="resetLW"
        />
      </aside>

      <main class="main">
        <EditorPane />
        <ResultsDrawer />
        <RefPanel />
        <QuickOpen />
        <div v-if="store.notice" ref="noticeEl" class="notice" :class="'notice-' + noticeKind" :style="noticeStyle" role="alert">
          <span v-if="noticeKind !== 'info'" class="notice-icon">
            <svg viewBox="0 0 16 16"><path d="M8 2.5 14 13H2z" /><path d="M8 6.5v3M8 11.2v.1" /></svg>
          </span>
          <div class="notice-text">
            <b>{{ noticeHead }}</b>
            <span v-if="noticeTail" class="notice-tail">{{ noticeTail }}</span>
          </div>
          <button class="notice-close" aria-label="关闭" @click="dismissNotice">
            <svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg>
          </button>
        </div>
      </main>

      <aside v-if="!store.sideCollapsed" class="side" :class="{ dragging: rDragging }" :style="sideStyle">
        <div
          class="side-resizer"
          title="拖拽调整宽度，双击恢复默认"
          @pointerdown="onRDown"
          @pointermove="onRMove"
          @pointerup="onRUp"
          @pointercancel="onRUp"
          @dblclick="resetRW"
        />
        <SidePanel />
      </aside>
    </div>

    <ContextMenu />
  </div>
</template>

<style scoped>
.side {
  position: relative;
  transition: width 0.15s ease;
}
.side.dragging,
.sidebar.dragging {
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

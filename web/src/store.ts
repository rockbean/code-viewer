import { reactive } from 'vue'
import { api, type Change, type Commit, type RepoInfo } from './api'

export type NoticeKind = 'error' | 'warning' | 'info'

export interface MenuState {
  x: number
  y: number
  path: string
  isDir: boolean
  ghost: boolean
}

export interface Cursor {
  path: string
  isDir: boolean
  ghost: boolean
}

// Shared UI state. Counters (treeVersion, fileVersion, gitVersion, revealSeq) are bumped to
// tell components to reload or react: they never hold data themselves.
export const store = reactive({
  repo: null as RepoInfo | null,
  changes: [] as Change[],
  commits: [] as Commit[],
  selected: '', // file open in the centre editor
  selectedDir: '', // folder picked in the tree; new files and folders go here ('' = root)
  cursor: null as Cursor | null, // last row clicked; target of keyboard shortcuts
  dirty: false, // centre editor has unsaved edits
  menu: null as MenuState | null,
  treeVersion: 0, // reload every folder listing
  fileVersion: 0, // reload the open file from disk
  gitVersion: 0, // git state changed; right panel reloads
  revealDir: '', // folder whose ancestors must be expanded after an insert
  revealSeq: 0,
  dark: localStorage.getItem('cv-theme') === 'dark',
  leftWidth: Number(localStorage.getItem('cv-left-w')) || 280, // left file tree width in px
  leftCollapsed: localStorage.getItem('cv-left-collapsed') === '1',
  sideWidth: Number(localStorage.getItem('cv-side-w')) || 380, // right panel width in px
  sideCollapsed: localStorage.getItem('cv-side-collapsed') === '1',
  mdOn: localStorage.getItem('cv-md-on') === '1', // Markdown preview section
  gitOn: localStorage.getItem('cv-git-on') !== '0', // Git section
  liveContent: '', // centre editor text including unsaved edits (feeds the preview)
  notice: '',
  noticeKind: 'info' as NoticeKind,
  noticeAnchored: false, // true when the notice is placed beside the queried symbol
})

export function errorMessage(e: unknown): string {
  if (e instanceof Error) return e.message
  // The LSP library rejects with plain objects that carry a message; show that text.
  if (e && typeof e === 'object' && 'message' in e && typeof (e as { message: unknown }).message === 'string') {
    return (e as { message: string }).message
  }
  return String(e)
}

let noticeTimer: number | undefined
// Errors are the default. Warnings auto-hide after 5 s (no pause on hover); errors stay 8 s.
const NOTICE_MS: Record<NoticeKind, number> = { error: 8000, warning: 5000, info: 3000 }
export function notify(msg: string, kind: NoticeKind = 'error', anchored = false) {
  store.notice = msg
  store.noticeKind = kind
  store.noticeAnchored = anchored
  window.clearTimeout(noticeTimer)
  noticeTimer = window.setTimeout(() => (store.notice = ''), NOTICE_MS[kind])
}

// Closes the notice at once (close button, Esc). Cancels its timer too.
export function dismissNotice() {
  window.clearTimeout(noticeTimer)
  store.notice = ''
}

// ---- paths -----------------------------------------------------------------

export function parentOf(p: string): string {
  const i = p.lastIndexOf('/')
  return i >= 0 ? p.slice(0, i) : ''
}

export function baseName(p: string): string {
  return p.slice(p.lastIndexOf('/') + 1)
}

export function joinPath(dir: string, name: string): string {
  return dir ? `${dir}/${name}` : name
}

export function isMarkdown(path: string): boolean {
  return /\.(md|markdown|mdown|mkd)$/i.test(path)
}

// ---- git state ---------------------------------------------------------------

// True when the open folder is inside a git work tree. Git features follow this flag.
export function gitEnabled(): boolean {
  return store.repo?.isGit === true
}

export async function refreshGit() {
  if (!gitEnabled()) {
    store.changes = []
    store.commits = []
    store.gitVersion++
    return
  }
  try {
    const s = await api.status()
    store.changes = s.changes
    store.commits = await api.log(100)
  } catch (e) {
    notify(errorMessage(e))
  }
  store.gitVersion++
}

export async function loadRepo() {
  try {
    store.repo = await api.repo()
  } catch (e) {
    notify(errorMessage(e))
    return
  }
  store.selectedDir = ''
  store.cursor = null
  await refreshGit()
  store.treeVersion++
  await openDefaultFile()
  if (store.repo?.warning) notify(store.repo.warning, 'warning')
}

// On opening a repo: open README, else README.md, else no file.
async function openDefaultFile() {
  setDirty(false)
  try {
    const entries = await api.tree('')
    const files = new Set(entries.filter((e) => !e.isDir).map((e) => e.name))
    store.selected = ['README', 'README.md'].find((n) => files.has(n)) ?? ''
  } catch {
    store.selected = ''
  }
}

export async function refreshTree() {
  store.treeVersion++
  await refreshGit()
}

// Expand every folder from the root down to `dir`, so a new item inside it is visible.
export function reveal(dir: string) {
  store.revealDir = dir
  store.revealSeq++
}

// 'M', 'A', 'D', 'R', 'U' (untracked). Prefers the unstaged state when both exist.
export function letterOf(c: Change): string {
  if (c.index === '?') return 'U'
  const w = c.worktree.trim() ? c.worktree : c.index
  return w.trim()
}

export function changeFor(path: string): Change | undefined {
  return store.changes.find((c) => c.path === path)
}

export function dirChanged(dir: string): boolean {
  const prefix = dir ? dir + '/' : ''
  return store.changes.some((c) => c.path.startsWith(prefix))
}

// Children of `dir` that exist in git (deleted in the worktree or the index) but
// not on disk. Shown in the tree as ghosts so deletions are visible.
export function missingChildren(dir: string): { name: string; isDir: boolean }[] {
  const prefix = dir ? dir + '/' : ''
  const seen = new Map<string, boolean>()
  for (const c of store.changes) {
    if (!(c.worktree === 'D' || c.index === 'D')) continue
    if (!c.path.startsWith(prefix)) continue
    const rest = c.path.slice(prefix.length)
    const slash = rest.indexOf('/')
    const name = slash >= 0 ? rest.slice(0, slash) : rest
    const isDir = slash >= 0
    seen.set(name, (seen.get(name) ?? false) || isDir)
  }
  return [...seen].map(([name, isDir]) => ({ name, isDir }))
}

// ---- selection and editor state ------------------------------------------------

export function setDirty(v: boolean) {
  store.dirty = v
}

export function selectFile(path: string) {
  if (!path || path === store.selected) return
  if (store.dirty && !window.confirm('当前文件有未保存的修改，确定切换？')) return
  store.selected = path
}

// ---- context menu -----------------------------------------------------------

export function openMenu(e: MouseEvent, path: string, isDir: boolean, ghost: boolean) {
  store.menu = { x: e.clientX, y: e.clientY, path, isDir, ghost }
}

export function closeMenu() {
  store.menu = null
}

// ---- panels and theme ----------------------------------------------------------

function persist(key: string, v: boolean) {
  localStorage.setItem(key, v ? '1' : '0')
}

export function toggleLeft() {
  store.leftCollapsed = !store.leftCollapsed
  persist('cv-left-collapsed', store.leftCollapsed)
}

export function toggleSide() {
  store.sideCollapsed = !store.sideCollapsed
  persist('cv-side-collapsed', store.sideCollapsed)
}

export function toggleMd() {
  store.mdOn = !store.mdOn
  persist('cv-md-on', store.mdOn)
}

export function toggleGit() {
  store.gitOn = !store.gitOn
  persist('cv-git-on', store.gitOn)
}

export function applyTheme() {
  document.documentElement.dataset.theme = store.dark ? 'dark' : 'light'
}

export function toggleTheme() {
  store.dark = !store.dark
  localStorage.setItem('cv-theme', store.dark ? 'dark' : 'light')
  applyTheme()
}

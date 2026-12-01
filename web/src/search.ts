import { reactive } from 'vue'
import { EditorView } from '@codemirror/view'
import { api, type SearchHit } from './api'
import { store, selectFile, errorMessage } from './store'

// Project search state, shared by the left "search" view and the bottom results drawer.
// Both read the same hits and the same current index, so they never disagree.
// It also holds the back and forward history of jumps.

export interface Jump {
  path: string
  focus?: boolean // move the keyboard focus into the editor once the file is shown
  line: number
  col: number // 1-based, in characters
  len: number // length of the match in characters
  seq: number // unique per jump, so the editor applies each jump once
}

export const finder = reactive({
  view: 'files' as 'files' | 'search', // left sidebar content
  query: '',
  regex: false,
  caseSensitive: false,
  word: false,
  hits: [] as SearchHit[],
  truncated: false,
  index: -1, // current hit; -1 when none is selected
  busy: false,
  error: '',
  expanded: true, // bottom drawer body open
  jump: null as Jump | null,
  seq: 0,
})

let timer: number | undefined
let reqId = 0

// Typing waits briefly before searching, so each keystroke does not hit the server.
export function scheduleSearch() {
  window.clearTimeout(timer)
  timer = window.setTimeout(() => void runSearch(), 250)
}

// Only the newest request may update the state; older responses are dropped.
export async function runSearch() {
  window.clearTimeout(timer)
  const id = ++reqId
  finder.error = ''
  if (!finder.query) {
    finder.hits = []
    finder.index = -1
    finder.truncated = false
    finder.busy = false
    return
  }
  finder.busy = true
  try {
    const r = await api.search({
      q: finder.query,
      regex: finder.regex,
      caseSensitive: finder.caseSensitive,
      word: finder.word,
    })
    if (id !== reqId) return
    finder.hits = r.results ?? []
    finder.truncated = r.truncated
    finder.index = -1
  } catch (e) {
    if (id !== reqId) return
    finder.hits = []
    finder.index = -1
    finder.truncated = false
    finder.error = errorMessage(e)
  } finally {
    if (id === reqId) finder.busy = false
  }
}

// ---- back and forward history -------------------------------------------------

// One place in a file: the file, the caret offset, and its line and column.
interface Spot {
  path: string
  pos: number
  line: number
  col: number // 1-based, in characters
}

const backStack: Spot[] = []
const fwdStack: Spot[] = []
const HIST_MAX = 100

// Only the editor that shows the selected file counts; a read-only version view does not.
let activeEditor: EditorView | null = null

export const navHist = reactive({ canBack: false, canForward: false })

function syncHist() {
  navHist.canBack = backStack.length > 0
  navHist.canForward = fwdStack.length > 0
}

export function setActiveEditor(v: EditorView) {
  activeEditor = v
}

export function releaseEditor(v: EditorView) {
  if (activeEditor === v) activeEditor = null
}

// The caret of the open file, or null when no editor shows it.
function here(): Spot | null {
  const v = activeEditor
  if (!v || !store.selected || !v.dom.isConnected) return null
  const head = v.state.selection.main.head
  const ln = v.state.doc.lineAt(head)
  return {
    path: store.selected,
    pos: head,
    line: ln.number,
    col: Array.from(ln.text.slice(0, head - ln.from)).length + 1,
  }
}

// Records the current place before a jump moves the caret. A new jump clears the forward history.
export function recordJump() {
  const h = here()
  if (!h) return
  const last = backStack[backStack.length - 1]
  if (!last || last.path !== h.path || last.pos !== h.pos) backStack.push(h)
  if (backStack.length > HIST_MAX) backStack.shift()
  fwdStack.length = 0
  syncHist()
}

// Moves to a place. Returns false when the user kept unsaved edits and cancelled the file switch.
function land(s: Spot): boolean {
  if (s.path === store.selected && activeEditor?.dom.isConnected) {
    const v = activeEditor
    const at = Math.min(s.pos, v.state.doc.length)
    v.dispatch({
      selection: { anchor: at },
      effects: EditorView.scrollIntoView(at, { y: 'center' }),
    })
    v.focus()
    return true
  }
  if (store.selected !== s.path) {
    selectFile(s.path)
    if (store.selected !== s.path) return false
  }
  finder.jump = { path: s.path, line: s.line, col: s.col, len: 0, seq: ++finder.seq, focus: true }
  return true
}

export function goBack() {
  const s = backStack.pop()
  if (!s) return syncHist()
  const h = here()
  if (!land(s)) {
    backStack.push(s)
    return syncHist()
  }
  if (h) fwdStack.push(h)
  syncHist()
}

export function goForward() {
  const s = fwdStack.pop()
  if (!s) return syncHist()
  const h = here()
  if (!land(s)) {
    fwdStack.push(s)
    return syncHist()
  }
  if (h) backStack.push(h)
  syncHist()
}

// ---- project search hits ------------------------------------------------------------

// Jumps to a hit. Records the current place first, so Back returns to it.
export function selectHit(i: number) {
  const h = finder.hits[i]
  if (!h) return
  recordJump()
  selectFile(h.path)
  if (store.selected !== h.path) return // the user kept unsaved edits and cancelled
  finder.index = i
  finder.jump = { path: h.path, line: h.line, col: h.col, len: h.match.length, seq: ++finder.seq }
}

// Moves to the next (delta = 1) or previous (delta = -1) hit, wrapping at the ends.
export function step(delta: number) {
  const n = finder.hits.length
  if (!n) return
  const base = finder.index < 0 ? (delta > 0 ? -1 : 0) : finder.index
  selectHit((((base + delta) % n) + n) % n)
}

// The editor reports a jump it has applied, so it is not applied again.
export function clearJump(seq: number) {
  if (finder.jump?.seq === seq) finder.jump = null
}

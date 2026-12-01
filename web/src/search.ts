import { reactive } from 'vue'
import { api, type SearchHit } from './api'
import { store, selectFile, errorMessage } from './store'

// Project search state, shared by the left "search" view and the bottom results drawer.
// Both read the same hits and the same current index, so they never disagree.

export interface Jump {
  path: string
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

// Opens the hit's file and asks the editor to select the match. If the user keeps
// unsaved edits and cancels the switch, nothing changes.
export function selectHit(i: number) {
  const h = finder.hits[i]
  if (!h) return
  selectFile(h.path)
  if (store.selected !== h.path) return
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

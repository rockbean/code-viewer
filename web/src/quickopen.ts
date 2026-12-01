import { reactive, watch } from 'vue'
import { api } from './api'
import { store, selectFile, reveal, errorMessage } from './store'

// File-name quick open (Cmd+P). Matching runs here, on the cached list from /api/files.

export interface QEntry {
  path: string
  isDir: boolean
}

export interface Scored {
  entry: QEntry
  hits: number[] // indices in entry.path that matched the query
  score: number
}

const RECENT_MAX = 20

export const qo = reactive({
  open: false,
  focusSeq: 0, // bumped to re-focus the input when Cmd+P is pressed while it is open
  query: '',
  includeDirs: false,
  all: [] as QEntry[],
  truncated: false,
  loading: false,
  error: '',
  index: 0,
  loadedWithDirs: null as boolean | null,
  stale: true,
  recent: [] as string[], // in-memory only, most recent first
})

// Any tree change (create, rename, delete, refresh, repo switch) makes the cached list stale.
watch(
  () => store.treeVersion,
  () => {
    qo.stale = true
  },
)

let reqId = 0

export async function loadEntries() {
  if (!qo.stale && qo.loadedWithDirs === qo.includeDirs) return
  const id = ++reqId
  qo.loading = true
  qo.error = ''
  try {
    const r = await api.files(qo.includeDirs)
    if (id !== reqId) return
    qo.all = r.entries
    qo.truncated = r.truncated
    qo.loadedWithDirs = qo.includeDirs
    qo.stale = false
  } catch (e) {
    if (id !== reqId) return
    qo.all = []
    qo.error = errorMessage(e)
  } finally {
    if (id === reqId) qo.loading = false
  }
}

// Characters of `query` must appear in `text` in order (case-insensitive).
// Each takes its leftmost free position. Returns the matched indices, or null.
export function fuzzy(text: string, query: string): number[] | null {
  const t = text.toLowerCase()
  const q = query.toLowerCase()
  const hits: number[] = []
  let from = 0
  for (const ch of q) {
    const at = t.indexOf(ch, from)
    if (at < 0) return null
    hits.push(at)
    from = at + ch.length
  }
  return hits
}

const BOUNDARY = /[\/._ -]/

// Higher is better. A match inside the file name beats one in a folder name; an exact
// or prefix name match beats a scattered one; adjacent and word-start hits add points;
// gaps and long paths subtract.
function score(path: string, query: string, hits: number[]): number {
  const ns = path.lastIndexOf('/') + 1
  const name = path.slice(ns).toLowerCase()
  const q = query.toLowerCase()
  let s = 0
  if (hits[0] >= ns) s += 100
  if (name === q) s += 1000
  else if (name.startsWith(q)) s += 300
  for (let i = 0; i < hits.length; i++) {
    const h = hits[i]
    if (i > 0 && h === hits[i - 1] + 1) s += 5
    if (h === 0 || BOUNDARY.test(path[h - 1])) s += 3
  }
  s -= (hits[hits.length - 1] - hits[0] + 1 - q.length) * 2
  s -= path.length * 0.05
  return s
}

// Results for the current query. With an empty query: recent files first, then the rest by path.
export function results(): Scored[] {
  const q = qo.query.trim()
  const pool = qo.includeDirs ? qo.all : qo.all.filter((e) => !e.isDir)
  if (!q) {
    const rank = new Map(qo.recent.map((p, i) => [p, i] as [string, number]))
    return pool
      .map((entry) => ({ entry, hits: [] as number[], score: 0 }))
      .sort((a, b) => {
        const ra = rank.get(a.entry.path) ?? Infinity
        const rb = rank.get(b.entry.path) ?? Infinity
        if (ra !== rb) return ra - rb
        return a.entry.path.localeCompare(b.entry.path)
      })
  }
  const out: Scored[] = []
  for (const entry of pool) {
    const hits = fuzzy(entry.path, q)
    if (hits) out.push({ entry, hits, score: score(entry.path, q, hits) })
  }
  return out.sort((a, b) => b.score - a.score || a.entry.path.localeCompare(b.entry.path))
}

export function openQuickOpen() {
  qo.open = true
  qo.query = ''
  qo.index = 0
  qo.focusSeq++
}

export function closeQuickOpen() {
  qo.open = false
}

function remember(path: string) {
  qo.recent = [path, ...qo.recent.filter((p) => p !== path)].slice(0, RECENT_MAX)
}

// A file opens in the editor. A folder becomes the target for new items and is revealed
// in the left tree; it is never opened as a file.
export function openEntry(e: QEntry) {
  closeQuickOpen()
  if (e.isDir) {
    store.selectedDir = e.path
    store.cursor = { path: e.path, isDir: true, ghost: false }
    reveal(e.path)
    return
  }
  selectFile(e.path)
  if (store.selected === e.path) remember(e.path)
}

import { reactive } from 'vue'
import { EditorView } from '@codemirror/view'
import { LSPPlugin } from '@codemirror/lsp-client'
import { api } from '../api'
import { store, notify as storeNotify, errorMessage, selectFile, type NoticeKind } from '../store'
import { finder, recordJump } from '../search'

// Notices from navigation are placed beside the queried symbol (see placeNearAnchor).
const notify = (msg: string, kind: NoticeKind = 'error') => storeNotify(msg, kind, true)

// Definition and reference navigation.
//
// Rules that keep results tied to the text the reader sees:
//  - The queried symbol is one whole identifier: the word under the caret, or the
//    selection when it is exactly an identifier. Other text is never looked up.
//  - Unsynced edits are pushed first. If the server still lacks some of them, the
//    lookup is not sent.
//  - A result is kept only when the text at its range equals the queried name in the
//    current document. Locations the server reports for other text are dropped.

interface Pos {
  line: number
  character: number
}
interface Range {
  start: Pos
  end: Pos
}
interface Loc {
  uri: string
  range: Range
}

export interface RefItem {
  path: string // repository-relative
  line: number // 1-based
  col: number // 1-based, in characters
  len: number // match length, in characters
  before: string
  match: string
  after: string
  same: boolean // lives in the file open in the editor
  from: number // offsets in the current document (same file only)
  to: number
}

// Screen position of the selected line, in viewport coordinates.
export interface Anchor {
  top: number
  bottom: number
  left: number
}

// The floating panel that lists several results. Plain reactive state; RefPanel.vue draws it.
export const refPanel = reactive({
  open: false,
  title: '',
  items: [] as RefItem[],
  index: 0,
  anchor: null as Anchor | null,
})

// The editor the last navigation came from. Used for same-file jumps.
let activeView: EditorView | null = null

const CTX = 40 // characters of context kept on each side
const IDENT = /^[\p{L}\p{N}_$]+$/u
const IDENT_CHAR = /[\p{L}\p{N}_$]/u

export function closeRefPanel() {
  refPanel.open = false
  refPanel.items = []
  refPanel.index = 0
  refPanel.anchor = null
}

// Takes a line and a match range, and returns the text around the match, capped at CTX characters.
function preview(line: string, from: number, to: number) {
  const b0 = Math.max(0, from - CTX)
  const a1 = Math.min(line.length, to + CTX)
  const before = (b0 > 0 ? '…' : '') + line.slice(b0, from)
  const after = line.slice(to, a1) + (a1 < line.length ? '…' : '')
  return {
    before: before.replace(/\s+/g, ' '),
    match: line.slice(from, to),
    after: after.replace(/\s+/g, ' '),
  }
}

// Repository-relative path of a file URI, or null when the file is outside the repository.
function relPath(uri: string): string | null {
  const root = store.repo?.root
  if (!root) return null
  let p: string
  try {
    p = decodeURIComponent(new URL(uri).pathname)
  } catch {
    return null
  }
  const prefix = root.endsWith('/') ? root : root + '/'
  return p.startsWith(prefix) ? p.slice(prefix.length) : null
}

// A definition answer is a Location, a Location[], a LocationLink[], or null.
function normalize(res: unknown): Loc[] {
  if (!res) return []
  const arr = Array.isArray(res) ? res : [res]
  const out: Loc[] = []
  for (const x of arr as Record<string, unknown>[]) {
    if (typeof x.targetUri === 'string') {
      const range = (x.targetSelectionRange ?? x.targetRange) as Range | undefined
      if (range) out.push({ uri: x.targetUri, range })
    } else if (typeof x.uri === 'string' && x.range) {
      out.push({ uri: x.uri, range: x.range as Range })
    }
  }
  return out
}

// The whole identifier around pos, or null when pos is not on one.
function wordRange(doc: { lineAt(p: number): { from: number; text: string } }, pos: number) {
  const line = doc.lineAt(pos)
  const t = line.text
  let s = pos - line.from
  let e = s
  while (s > 0 && IDENT_CHAR.test(t[s - 1])) s--
  while (e < t.length && IDENT_CHAR.test(t[e])) e++
  if (s === e) return null
  return { from: line.from + s, to: line.from + e }
}

// Screen position of the first character at pos. A symbol scrolled out of view is
// brought back first, so the panel always has an anchor on screen.
function anchorAt(view: EditorView, pos: number): Anchor {
  const at = Math.min(pos, view.state.doc.length)
  view.dispatch({ effects: EditorView.scrollIntoView(at, { y: 'nearest' }) })
  const c = view.coordsAtPos(at)
  if (c) return { top: c.top, bottom: c.bottom, left: c.left }
  const r = view.dom.getBoundingClientRect()
  return { top: r.top, bottom: r.top, left: r.left + 16 }
}

// The one placement rule for every floating message beside the queried symbol (the
// reference panel and the navigation notices). The top edge sits just below the anchor's
// line, the left edge on the anchor's left. With no room below, it goes above the line.
// It never leaves the host.
export function placeNearAnchor(a: Anchor, host: HTMLElement, w: number, h: number): { top: number; left: number } {
  const hr = host.getBoundingClientRect()
  const left = Math.min(Math.max(a.left - hr.left, 8), Math.max(8, host.clientWidth - w - 8))
  const below = hr.bottom - a.bottom
  const above = a.top - hr.top
  if (below >= h + 8 || below >= above) return { top: a.bottom - hr.top + 2, left }
  return { top: Math.max(8, a.top - hr.top - h - 2), left }
}

// Jumps to one result. Same-file results select the match in the editor; other files
// go through the existing project jump, which opens the file and selects the match.
export function jumpTo(item: RefItem) {
  closeRefPanel()
  recordJump()
  if (item.same && activeView?.dom.isConnected && item.path === store.selected) {
    const v = activeView
    v.dispatch({
      selection: { anchor: item.from, head: item.to },
      effects: EditorView.scrollIntoView(item.from, { y: 'center' }),
    })
    v.focus()
    return
  }
  if (store.selected !== item.path) {
    selectFile(item.path)
    if (store.selected !== item.path) return // the user kept unsaved edits and cancelled
  }
  finder.jump = { path: item.path, line: item.line, col: item.col, len: item.len, seq: ++finder.seq }
}

type Entry = RefItem | { pending: true; rel: string; range: Range }

// Shared by definition and references. `method` is the LSP request, `extra` its extra params.
async function runNav(view: EditorView, method: string, extra: Record<string, unknown>, title: string) {
  const plugin = LSPPlugin.get(view)
  if (!plugin) return
  const doc = view.state.doc
  const sel = view.state.selection.main

  // The queried symbol: the whole word under the caret, or the selection if it is one identifier.
  let range: { from: number; to: number } | null = null
  let reason = ''
  if (sel.empty) {
    range = wordRange(doc, sel.head)
    reason = '光标处不是符号'
  } else if (IDENT.test(doc.sliceString(sel.from, sel.to))) {
    range = { from: sel.from, to: sel.to }
  } else {
    reason = '选中的内容不是一个符号'
  }
  // Every notice of this lookup and the reference panel share one anchor: the first
  // character of the symbol, or of the selection, or the caret when there is no symbol.
  refPanel.anchor = anchorAt(view, range ? range.from : sel.head)
  if (!range) {
    notify(reason, 'info')
    return
  }
  const name = doc.sliceString(range.from, range.to)
  const caret = range.from

  activeView = view
  const client = plugin.client
  const uri = plugin.uri

  // Without incremental or full sync, the server never sees unsaved edits, so its
  // answers are about the saved text. Such answers are wrong for an edited symbol, so
  // the lookup is refused instead. supportSync is set by the library during initialize.
  const syncKind = (client as unknown as { supportSync: number }).supportSync
  if (!syncKind && !plugin.syncedDoc.eq(doc)) {
    notify('语言服务器不支持未保存内容同步，请先保存文件再查询', 'warning')
    return
  }

  // Push the unsynced edits. If the server still lacks some of them, its positions
  // refer to other text, so the lookup is not sent at all.
  client.sync()
  console.debug('[lsp] sync before query', { supportSync: syncKind, unsynced: !plugin.unsyncedChanges.empty, name })
  if (!plugin.unsyncedChanges.empty) {
    notify('文件尚未同步到语言服务器，请稍后重试', 'warning')
    return
  }
  const pos = plugin.toPosition(caret)

  const entries: Entry[] = []
  try {
    await client.withMapping(async (mapping) => {
      const res = await client.request<Record<string, unknown>, unknown>(method, {
        textDocument: { uri },
        position: pos,
        ...extra,
      })
      console.debug('[lsp] request', { method, pos, name, result: res })
      for (const l of normalize(res)) {
        const rel = relPath(l.uri)
        if (rel === null) continue
        if (rel !== store.selected) {
          entries.push({ pending: true, rel, range: l.range })
          continue
        }
        // Same file: map into the current text while the mapping is alive.
        let mapped: [number, number] | null = null
        try {
          mapped = [mapping.mapPosition(uri, l.range.start, 1), mapping.mapPosition(uri, l.range.end, -1)]
        } catch {
          mapped = null // the position does not exist in the text the server had
        }
        if (!mapped) continue
        const [from, to] = mapped
        const cur = view.state.doc
        if (from < 0 || to > cur.length || to < from) continue
        // The text at the result must be the queried name; otherwise it is another symbol.
        if (cur.sliceString(from, to) !== name) continue
        const ln = cur.lineAt(from)
        const s = from - ln.from
        const e = to - ln.from
        const p = preview(ln.text, s, e)
        entries.push({
          path: rel,
          line: ln.number,
          col: Array.from(ln.text.slice(0, s)).length + 1,
          len: Array.from(p.match).length,
          before: p.before,
          match: p.match,
          after: p.after,
          same: true,
          from,
          to,
        })
      }
    })
  } catch (e) {
    notify(errorMessage(e))
    return
  }

  // Other files are read from disk for the preview. Unsaved edits in them are not shown.
  const cache = new Map<string, string[]>()
  const items: RefItem[] = []
  for (const en of entries) {
    if (!('pending' in en)) {
      items.push(en)
      continue
    }
    let lines = cache.get(en.rel)
    if (!lines) {
      try {
        lines = (await api.readFile(en.rel)).content.split('\n')
      } catch {
        lines = []
      }
      cache.set(en.rel, lines)
    }
    const lineIdx = en.range.start.line
    if (lineIdx < 0 || lineIdx >= lines.length) continue
    const lineText = lines[lineIdx]
    const s = Math.min(en.range.start.character, lineText.length)
    const eRaw = en.range.end.line === en.range.start.line ? en.range.end.character : lineText.length
    const e = Math.min(Math.max(eRaw, s), lineText.length)
    if (lineText.slice(s, e) !== name) continue
    const p = preview(lineText, s, e)
    items.push({
      path: en.rel,
      line: lineIdx + 1,
      col: Array.from(lineText.slice(0, s)).length + 1,
      len: Array.from(p.match).length,
      before: p.before,
      match: p.match,
      after: p.after,
      same: false,
      from: -1,
      to: -1,
    })
  }

  if (items.length === 0) {
    notify(`未找到${title}`, 'info')
    return
  }
  if (items.length === 1) {
    jumpTo(items[0])
    return
  }
  refPanel.title = title
  refPanel.items = items
  refPanel.index = 0
  refPanel.open = true
}

export async function gotoDefinition(view: EditorView) {
  await runNav(view, 'textDocument/definition', {}, '定义')
}

export async function findReferences(view: EditorView) {
  await runNav(view, 'textDocument/references', { context: { includeDeclaration: true } }, '引用')
}

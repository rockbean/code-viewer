import type { EditorView, Panel, ViewUpdate } from '@codemirror/view'
import {
  SearchQuery,
  getSearchQuery,
  setSearchQuery,
  findNext,
  findPrevious,
  closeSearchPanel,
} from '@codemirror/search'

// Find bar for the editor (Cmd+F). CodeMirror's search engine does the matching;
// this file only draws the bar. Counts stop at MAX_COUNT to keep typing fast.
const MAX_COUNT = 999

type Opt = 'case' | 'word' | 'regex'

const TEMPLATE = `
<input class="cv-find-input" type="text" main-field="true" spellcheck="false" aria-label="查找" />
<span class="cv-find-count" aria-live="polite"></span>
<button type="button" class="cv-find-btn" data-act="prev" title="上一个（Shift+Enter）" aria-label="上一个">
  <svg viewBox="0 0 16 16"><path d="M4 9.5 8 5.5l4 4" /></svg>
</button>
<button type="button" class="cv-find-btn" data-act="next" title="下一个（Enter）" aria-label="下一个">
  <svg viewBox="0 0 16 16"><path d="M4 6.5 8 10.5l4-4" /></svg>
</button>
<button type="button" class="cv-find-toggle" data-opt="case" title="区分大小写" aria-label="区分大小写" aria-pressed="false">Aa</button>
<button type="button" class="cv-find-toggle" data-opt="word" title="整词匹配" aria-label="整词匹配" aria-pressed="false">ab</button>
<button type="button" class="cv-find-toggle" data-opt="regex" title="正则表达式" aria-label="正则表达式" aria-pressed="false">.*</button>
<button type="button" class="cv-find-btn" data-act="close" title="关闭（Esc）" aria-label="关闭">
  <svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg>
</button>`

// Counts matches and finds the one under the main selection (1-based, 0 when none is selected).
function countMatches(view: EditorView, q: SearchQuery): { total: number; current: number; capped: boolean } {
  const sel = view.state.selection.main
  const cursor = q.getCursor(view.state)
  let total = 0
  let current = 0
  let r = cursor.next()
  while (!r.done) {
    total++
    if (!current && r.value.from === sel.from && r.value.to === sel.to) current = total
    if (total > MAX_COUNT) break
    r = cursor.next()
  }
  return { total: Math.min(total, MAX_COUNT + 1), current, capped: total > MAX_COUNT }
}

// Moves the selection to the first match at or after the cursor (wraps to the top).
function selectFirstMatch(view: EditorView, q: SearchQuery) {
  const from = view.state.selection.main.from
  let cursor = q.getCursor(view.state, from)
  let r = cursor.next()
  if (r.done) {
    cursor = q.getCursor(view.state, 0)
    r = cursor.next()
  }
  if (!r.done) {
    view.dispatch({ selection: { anchor: r.value.from, head: r.value.to }, scrollIntoView: true })
  }
}

export function createFindPanel(view: EditorView): Panel {
  const dom = document.createElement('div')
  dom.className = 'cv-find'
  dom.innerHTML = TEMPLATE

  const input = dom.querySelector<HTMLInputElement>('.cv-find-input')!
  const countEl = dom.querySelector<HTMLElement>('.cv-find-count')!
  const toggles: Record<Opt, HTMLButtonElement> = {
    case: dom.querySelector<HTMLButtonElement>('[data-opt="case"]')!,
    word: dom.querySelector<HTMLButtonElement>('[data-opt="word"]')!,
    regex: dom.querySelector<HTMLButtonElement>('[data-opt="regex"]')!,
  }

  // Start from the query CodeMirror prepared (it pre-fills the selected text).
  const init = getSearchQuery(view.state)
  input.value = init.search
  const opts: Record<Opt, boolean> = { case: init.caseSensitive, word: init.wholeWord, regex: init.regexp }

  function paintToggles() {
    for (const key of Object.keys(opts) as Opt[]) {
      toggles[key].setAttribute('aria-pressed', String(opts[key]))
      toggles[key].classList.toggle('on', opts[key])
    }
  }

  function refresh() {
    const q = getSearchQuery(view.state)
    input.classList.toggle('cv-find-invalid', !q.valid && q.search !== '')
    if (!q.search) {
      countEl.textContent = ''
      return
    }
    if (!q.valid) {
      countEl.textContent = '0/0'
      return
    }
    const { total, current, capped } = countMatches(view, q)
    const totalText = capped ? `${MAX_COUNT}+` : String(total)
    countEl.textContent = `${current}/${totalText}`
  }

  // Writes the bar's inputs into the editor's search state.
  function commit(moveToFirst: boolean) {
    const q = new SearchQuery({
      search: input.value,
      caseSensitive: opts.case,
      wholeWord: opts.word,
      regexp: opts.regex,
    })
    view.dispatch({ effects: setSearchQuery.of(q) })
    if (moveToFirst && q.valid && q.search) selectFirstMatch(view, q)
  }

  input.addEventListener('input', () => commit(true))

  input.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault()
      if (e.shiftKey) findPrevious(view)
      else findNext(view)
    } else if (e.key === 'Escape') {
      e.preventDefault()
      closeSearchPanel(view)
      view.focus()
    }
  })

  dom.addEventListener('click', (e) => {
    const btn = (e.target as HTMLElement).closest<HTMLButtonElement>('button')
    if (!btn || !dom.contains(btn)) return
    const act = btn.dataset.act
    const opt = btn.dataset.opt as Opt | undefined
    if (act === 'next') findNext(view)
    else if (act === 'prev') findPrevious(view)
    else if (act === 'close') {
      closeSearchPanel(view)
      view.focus()
    } else if (opt) {
      opts[opt] = !opts[opt]
      paintToggles()
      commit(true)
      input.focus()
    }
  })

  paintToggles()
  refresh()

  return {
    dom,
    top: true,
    mount() {
      // CodeMirror also focuses the element marked main-field when the bar is reopened.
      input.focus()
      input.select()
    },
    update(u: ViewUpdate) {
      const q = getSearchQuery(u.state)
      // Pick up a query set elsewhere (for example, a new selection pre-filled on open).
      if (document.activeElement !== input) {
        if (input.value !== q.search) input.value = q.search
        opts.case = q.caseSensitive
        opts.word = q.wholeWord
        opts.regex = q.regexp
        paintToggles()
      }
      refresh()
    },
  }
}

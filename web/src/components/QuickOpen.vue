<script setup lang="ts">
import { computed, ref, watch, nextTick } from 'vue'
import { qo, loadEntries, results, openEntry, closeQuickOpen, type Scored } from '../quickopen'

const MAX_SHOWN = 50

const list = computed(() => results())
const shown = computed(() => list.value.slice(0, MAX_SHOWN))
const inputEl = ref<HTMLInputElement | null>(null)
const listEl = ref<HTMLElement | null>(null)

const meta = computed(() => {
  if (qo.loading) return '加载中…'
  if (qo.error) return ''
  let t = `${list.value.length} 项`
  if (list.value.length > MAX_SHOWN) t += `，显示前 ${MAX_SHOWN} 项`
  if (qo.truncated) t += '（文件数超过上限，部分文件未列出）'
  return t
})

watch(
  () => [qo.open, qo.focusSeq] as const,
  async ([open]) => {
    if (!open) return
    void loadEntries()
    await nextTick()
    inputEl.value?.focus()
  },
)

watch(
  () => qo.includeDirs,
  () => {
    qo.index = 0
    void loadEntries()
  },
)

watch(
  () => qo.query,
  () => {
    qo.index = 0
  },
)

// Keep the highlighted row visible while moving with the arrow keys.
watch(
  () => qo.index,
  async () => {
    await nextTick()
    listEl.value?.querySelector('.qo-item.active')?.scrollIntoView({ block: 'nearest' })
  },
)

function onKey(e: KeyboardEvent) {
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    qo.index = Math.max(0, Math.min(qo.index + 1, shown.value.length - 1))
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    qo.index = Math.max(0, qo.index - 1)
  } else if (e.key === 'Enter') {
    e.preventDefault()
    const s = shown.value[qo.index]
    if (s) openEntry(s.entry)
  } else if (e.key === 'Escape') {
    e.preventDefault()
    closeQuickOpen()
  }
}

function toggleDirs() {
  qo.includeDirs = !qo.includeDirs
  inputEl.value?.focus()
}

// Splits a path into runs of matched and unmatched characters, so matches can be bolded.
interface Seg {
  t: string
  hit: boolean
}
function segs(path: string, hits: number[], from: number, to: number): Seg[] {
  const out: Seg[] = []
  for (let i = from; i < to; i++) {
    const hit = hits.includes(i)
    const last = out[out.length - 1]
    if (last && last.hit === hit) last.t += path[i]
    else out.push({ t: path[i], hit })
  }
  return out
}
function dirSegs(s: Scored): Seg[] {
  const ns = s.entry.path.lastIndexOf('/') + 1
  return segs(s.entry.path, s.hits, 0, ns)
}
function nameSegs(s: Scored): Seg[] {
  const ns = s.entry.path.lastIndexOf('/') + 1
  return segs(s.entry.path, s.hits, ns, s.entry.path.length)
}
</script>

<template>
  <div v-if="qo.open" class="qo-mask" @mousedown.self="closeQuickOpen">
    <div class="qo" role="dialog" aria-label="按文件名打开">
      <div class="qo-input-row">
        <input
          ref="inputEl"
          class="qo-input"
          type="text"
          placeholder="按文件名查找"
          aria-label="按文件名查找"
          spellcheck="false"
          :value="qo.query"
          @input="qo.query = ($event.target as HTMLInputElement).value"
          @keydown="onKey"
        />
        <button
          type="button"
          class="qo-toggle"
          :class="{ on: qo.includeDirs }"
          :aria-pressed="qo.includeDirs"
          title="包含文件夹"
          aria-label="包含文件夹"
          @click="toggleDirs"
        >
          <svg viewBox="0 0 16 16"><path d="M2 4.5A1.5 1.5 0 0 1 3.5 3h2.8l1.4 1.5h4.8A1.5 1.5 0 0 1 14 6v5.5a1.5 1.5 0 0 1-1.5 1.5h-9A1.5 1.5 0 0 1 2 11.5z" /></svg>
        </button>
      </div>
      <div class="qo-meta">{{ meta }}</div>
      <p v-if="qo.error" class="qo-error">{{ qo.error }}</p>
      <div ref="listEl" class="qo-list">
        <div
          v-for="(s, i) in shown"
          :key="s.entry.path"
          class="qo-item"
          :class="{ active: i === qo.index }"
          :title="s.entry.path"
          @mouseenter="qo.index = i"
          @click="openEntry(s.entry)"
        >
          <span class="qo-name"><span
            v-for="(g, k) in nameSegs(s)"
            :key="k"
            :class="{ hit: g.hit }"
          >{{ g.t }}</span></span>
          <span class="qo-dir"><span
            v-for="(g, k) in dirSegs(s)"
            :key="k"
            :class="{ hit: g.hit }"
          >{{ g.t }}</span></span>
          <span v-if="s.entry.isDir" class="qo-tag">文件夹</span>
        </div>
        <div v-if="!shown.length && !qo.loading && !qo.error" class="qo-empty">无匹配</div>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* Covers the editor column; a click outside the panel closes it. */
.qo-mask {
  position: absolute;
  inset: 0;
  z-index: 70;
}
.qo {
  position: absolute;
  top: 8px;
  left: 50%;
  transform: translateX(-50%);
  width: min(560px, calc(100% - 32px));
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 8px;
  box-shadow: 0 8px 28px rgba(0, 0, 0, 0.25);
  overflow: hidden;
}
.qo-input-row {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 8px;
  border-bottom: 1px solid var(--border);
}
.qo-input {
  flex: 1;
  min-width: 0;
  padding: 5px 8px;
}
.qo-toggle {
  width: 28px;
  height: 26px;
  padding: 0;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border-color: transparent;
  color: var(--muted);
}
.qo-toggle svg {
  width: 15px;
  height: 15px;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.4;
  stroke-linecap: round;
  stroke-linejoin: round;
}
.qo-toggle.on {
  background: var(--sel-bg);
  border-color: var(--accent);
  color: var(--accent);
}
.qo-meta {
  padding: 4px 10px;
  font-size: 12px;
  color: var(--muted);
}
.qo-error {
  margin: 0;
  padding: 4px 10px;
  font-size: 12px;
  color: var(--del-text);
}
.qo-list {
  max-height: 360px;
  overflow: auto;
  padding-bottom: 6px;
}
.qo-item {
  display: flex;
  align-items: baseline;
  gap: 8px;
  padding: 4px 10px;
  cursor: pointer;
  white-space: nowrap;
  overflow: hidden;
}
.qo-item.active {
  background: var(--sel-bg);
}
.qo-name {
  font-size: 13px;
  flex-shrink: 0;
  max-width: 60%;
  overflow: hidden;
  text-overflow: ellipsis;
}
.qo-dir {
  font-size: 12px;
  color: var(--muted);
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.qo-tag {
  margin-left: auto;
  font-size: 11px;
  color: var(--muted);
  border: 1px solid var(--border);
  border-radius: 4px;
  padding: 0 4px;
}
.qo-item .hit {
  color: var(--accent);
  font-weight: 700;
}
.qo-empty {
  padding: 10px;
  font-size: 13px;
  color: var(--muted);
}
</style>

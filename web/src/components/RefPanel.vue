<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { refPanel, jumpTo, closeRefPanel, placeNearAnchor } from '../lsp/nav'

const list = ref<HTMLElement | null>(null)
const box = ref<HTMLElement | null>(null)
const pos = ref<Record<string, string>>({ top: '0px', left: '0px' })

// Places the panel next to the selected line: below it, or above it when there is
// more room there. The panel stays inside the editor column horizontally.
function place() {
  const el = box.value
  const a = refPanel.anchor
  if (!el || !a) return
  const host = el.offsetParent as HTMLElement | null
  if (!host) return
  const p = placeNearAnchor(a, host, el.offsetWidth, el.offsetHeight)
  pos.value = { top: `${p.top}px`, left: `${p.left}px` }
}

watch(
  [() => refPanel.open, () => refPanel.anchor],
  () => {
    void nextTick(place)
  },
)

// While the panel is open it takes Escape, the arrow keys and Enter, unless focus is
// in a text box (a search box keeps its own keys).
function onKey(e: KeyboardEvent) {
  if (!refPanel.open) return
  if (e.target instanceof HTMLInputElement) return
  if (e.key === 'Escape') {
    e.preventDefault()
    closeRefPanel()
    return
  }
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    refPanel.index = Math.min(refPanel.index + 1, refPanel.items.length - 1)
    return
  }
  if (e.key === 'ArrowUp') {
    e.preventDefault()
    refPanel.index = Math.max(refPanel.index - 1, 0)
    return
  }
  if (e.key === 'Enter') {
    const it = refPanel.items[refPanel.index]
    if (it) {
      e.preventDefault()
      jumpTo(it)
    }
  }
}

watch(
  () => refPanel.index,
  async () => {
    await nextTick()
    list.value?.querySelector('.refp-row.active')?.scrollIntoView({ block: 'nearest' })
  },
)

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div v-if="refPanel.open" ref="box" class="refp" role="dialog" :aria-label="refPanel.title" :style="pos">
    <div class="refp-head">
      <b>{{ refPanel.title }}</b>
      <span class="muted">{{ refPanel.items.length }} 处</span>
      <span class="spacer" />
      <button class="refp-close" type="button" title="关闭（Esc）" aria-label="关闭" @click="closeRefPanel">
        <svg viewBox="0 0 16 16"><path d="M4 4l8 8M12 4l-8 8" /></svg>
      </button>
    </div>
    <div ref="list" class="refp-list">
      <div
        v-for="(it, i) in refPanel.items"
        :key="i"
        class="refp-row"
        :class="{ active: i === refPanel.index }"
        @mouseenter="refPanel.index = i"
        @click="jumpTo(it)"
      >
        <span class="refp-loc">{{ it.path }}:{{ it.line }}</span>
        <span class="refp-txt">{{ it.before }}<mark>{{ it.match }}</mark>{{ it.after }}</span>
      </div>
    </div>
  </div>
</template>

<style scoped>
/* Floats inside the editor column, next to the selected line (see place()). */
.refp {
  position: absolute;
  top: 0;
  left: 0;
  z-index: 65;
  width: min(600px, calc(100% - 16px));
  /* Fixed cap: longer result lists scroll inside the panel, the header stays in view. */
  max-height: 320px;
  display: flex;
  flex-direction: column;
  background: var(--panel);
  border: 1px solid var(--border);
  border-radius: 8px;
  box-shadow: 0 8px 28px rgba(0, 0, 0, 0.25);
  overflow: hidden;
}
.refp-head {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 6px 10px;
  border-bottom: 1px solid var(--border);
  font-size: 13px;
}
.spacer { flex: 1; }
.refp-close {
  width: 24px;
  height: 24px;
  padding: 2px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  background: transparent;
  border-color: transparent;
}
.refp-close svg {
  width: 100%;
  height: 100%;
  fill: none;
  stroke: currentColor;
  stroke-width: 1.5;
  stroke-linecap: round;
}
.refp-list {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 4px 0;
  font: 12.5px/1.6 var(--mono);
}
.refp-row {
  display: flex;
  gap: 10px;
  padding: 2px 10px;
  cursor: pointer;
  white-space: pre;
  overflow: hidden;
}
.refp-row:hover,
.refp-row.active {
  background: var(--sel-bg);
}
.refp-loc {
  flex-shrink: 0;
  max-width: 40%;
  overflow: hidden;
  text-overflow: ellipsis;
  color: var(--muted);
}
.refp-txt {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}
.refp-txt mark {
  background: color-mix(in srgb, var(--accent) 30%, transparent);
  color: inherit;
  border-radius: 2px;
}
</style>

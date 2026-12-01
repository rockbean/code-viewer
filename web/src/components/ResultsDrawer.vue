<script setup lang="ts">
import { computed } from 'vue'
import { finder, selectHit, step } from '../search'
import './search.css'

// Bottom drawer: every hit on one line, grouped by file. Shares the index with the left list.
const rows = computed(() =>
  finder.hits.map((h, i) => ({
    h,
    i,
    newFile: i === 0 || finder.hits[i - 1].path !== h.path,
  })),
)

const title = computed(() => {
  if (finder.busy) return '搜索中…'
  if (!finder.hits.length) return '无结果'
  return `${finder.hits.length} 处${finder.truncated ? '（已截断）' : ''}`
})
</script>

<template>
  <section v-if="finder.query" class="drawer">
    <div class="drawer-head">
      <button
        class="icon-btn"
        :title="finder.expanded ? '收起结果' : '展开结果'"
        :aria-label="finder.expanded ? '收起结果' : '展开结果'"
        @click="finder.expanded = !finder.expanded"
      >
        <svg viewBox="0 0 16 16"><path v-if="finder.expanded" d="M4 6.5 8 10.5l4-4" /><path v-else d="M6.5 4 10.5 8l-4 4" /></svg>
      </button>
      <span class="drawer-title">{{ title }}</span>
      <span class="spacer" />
      <button
        class="icon-btn"
        :disabled="!finder.hits.length"
        title="上一个（Shift+F3）"
        aria-label="上一个"
        @click="step(-1)"
      >
        <svg viewBox="0 0 16 16"><path d="M4 9.5 8 5.5l4 4" /></svg>
      </button>
      <button
        class="icon-btn"
        :disabled="!finder.hits.length"
        title="下一个（F3）"
        aria-label="下一个"
        @click="step(1)"
      >
        <svg viewBox="0 0 16 16"><path d="M4 6.5 8 10.5l4-4" /></svg>
      </button>
    </div>
    <div v-if="finder.expanded" class="drawer-list">
      <template v-for="r in rows" :key="r.i">
        <div v-if="r.newFile" class="drawer-file">{{ r.h.path }}</div>
        <div class="drawer-row" :class="{ active: finder.index === r.i }" @click="selectHit(r.i)">
          <span class="ln">{{ r.h.line }}</span>
          <span class="bar">│</span>
          <span class="txt">{{ r.h.before }}<mark>{{ r.h.match }}</mark>{{ r.h.after }}</span>
        </div>
      </template>
    </div>
  </section>
</template>

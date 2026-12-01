<script setup lang="ts">
import { computed } from 'vue'
import type { SearchHit } from '../api'
import { finder, scheduleSearch, runSearch, selectHit } from '../search'
import './search.css'

interface Item {
  hit: SearchHit
  index: number // position in finder.hits, shared with the drawer
}
interface Group {
  path: string
  items: Item[]
}

// Hits arrive in file order, so consecutive hits with the same path form one group.
const groups = computed<Group[]>(() => {
  const out: Group[] = []
  finder.hits.forEach((hit, index) => {
    const last = out[out.length - 1]
    if (last && last.path === hit.path) last.items.push({ hit, index })
    else out.push({ path: hit.path, items: [{ hit, index }] })
  })
  return out
})

const summary = computed(() => {
  if (!finder.query) return ''
  if (finder.busy) return '搜索中…'
  if (finder.error) return ''
  if (!finder.hits.length) return '无结果'
  return `${finder.hits.length} 处${finder.truncated ? '（结果已截断）' : ''}`
})

type Opt = 'caseSensitive' | 'word' | 'regex'

function onInput(e: Event) {
  finder.query = (e.target as HTMLInputElement).value
  scheduleSearch()
}

function toggle(opt: Opt) {
  finder[opt] = !finder[opt]
  void runSearch()
}
</script>

<template>
  <div class="search-view">
    <div class="search-row">
      <input
        class="search-input"
        type="text"
        placeholder="搜索内容"
        aria-label="搜索内容"
        spellcheck="false"
        :value="finder.query"
        @input="onInput"
        @keydown.enter="runSearch"
      />
    </div>
    <div class="search-toggles">
      <button
        type="button"
        class="search-toggle"
        :class="{ on: finder.caseSensitive }"
        :aria-pressed="finder.caseSensitive"
        title="区分大小写"
        aria-label="区分大小写"
        @click="toggle('caseSensitive')"
      >Aa</button>
      <button
        type="button"
        class="search-toggle"
        :class="{ on: finder.word }"
        :aria-pressed="finder.word"
        title="整词匹配"
        aria-label="整词匹配"
        @click="toggle('word')"
      >ab</button>
      <button
        type="button"
        class="search-toggle"
        :class="{ on: finder.regex }"
        :aria-pressed="finder.regex"
        title="正则表达式"
        aria-label="正则表达式"
        @click="toggle('regex')"
      >.*</button>
    </div>
    <div class="search-meta">{{ summary }}</div>
    <p v-if="finder.error" class="error pad">{{ finder.error }}</p>
    <div class="search-list">
      <div v-for="g in groups" :key="g.path" class="search-group">
        <div class="search-file" :title="g.path">{{ g.path }} <span class="muted">{{ g.items.length }}</span></div>
        <div
          v-for="it in g.items"
          :key="it.index"
          class="search-hit"
          :class="{ active: finder.index === it.index }"
          @click="selectHit(it.index)"
        >
          <span class="ln">{{ it.hit.line }}</span>
          <span class="txt">{{ it.hit.before }}<mark>{{ it.hit.match }}</mark>{{ it.hit.after }}</span>
        </div>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { marked } from 'marked'
import DOMPurify from 'dompurify'
import { store, isMarkdown } from '../store'

// Renders the centre editor's text (including unsaved edits) as Markdown.
const html = computed(() => {
  if (!isMarkdown(store.selected)) return ''
  const raw = marked.parse(store.liveContent, { async: false }) as string
  return DOMPurify.sanitize(raw)
})

// Links would navigate the app away; open them in a new tab instead.
function onClick(e: MouseEvent) {
  const a = (e.target as HTMLElement).closest('a')
  if (!a) return
  e.preventDefault()
  const href = a.getAttribute('href')
  if (href) window.open(href, '_blank', 'noopener')
}
</script>

<template>
  <div class="md-view">
    <p v-if="!isMarkdown(store.selected)" class="muted pad">当前文件不是 Markdown</p>
    <div v-else class="md-body" @click="onClick" v-html="html" />
  </div>
</template>

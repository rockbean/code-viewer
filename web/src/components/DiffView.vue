<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ diff: string }>()

const lines = computed(() =>
  props.diff.split('\n').map((text) => {
    let cls = 'ctx'
    if (/^(diff |index |\+\+\+ |--- )/.test(text)) cls = 'meta'
    else if (text.startsWith('@@')) cls = 'hunk'
    else if (text.startsWith('+')) cls = 'add'
    else if (text.startsWith('-')) cls = 'del'
    return { cls, text }
  }),
)
</script>

<template>
  <div class="diff">
    <div v-if="!diff" class="muted pad">没有差异</div>
    <template v-else>
      <div v-for="(l, i) in lines" :key="i" class="dline" :class="l.cls">{{ l.text || ' ' }}</div>
    </template>
  </div>
</template>

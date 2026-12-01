<script setup lang="ts">
import GitSection from './GitSection.vue'
import MarkdownView from './MarkdownView.vue'
import { store } from '../store'
</script>

<template>
  <div class="side-stack">
    <section v-if="store.mdOn" class="side-section">
      <div class="section-title">Markdown 渲染</div>
      <MarkdownView />
    </section>
    <section v-if="store.gitOn && store.repo?.isGit" class="side-section">
      <div class="section-title">Git</div>
      <GitSection />
    </section>
    <p v-if="!store.mdOn && !(store.gitOn && store.repo?.isGit)" class="muted pad center">
      点击顶部工具栏的按钮打开 Markdown 渲染或 Git 面板
    </p>
  </div>
</template>

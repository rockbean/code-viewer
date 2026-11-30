<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { api, type FileContent } from '../api'
import { store, setDirty, notify, errorMessage, refreshGit } from '../store'
import CodeEditor from './CodeEditor.vue'

// Centre pane: always shows the workspace copy of the selected file.
const original = ref('')
const content = ref('')
const loaded = ref(false)
const error = ref('')
const dirty = ref(false)

function recomputeDirty() {
  dirty.value = loaded.value && content.value !== original.value
  setDirty(dirty.value)
}

async function load(p: string) {
  loaded.value = false
  error.value = ''
  original.value = ''
  content.value = ''
  store.liveContent = ''
  if (!p) return
  try {
    const f: FileContent = await api.readFile(p)
    original.value = f.content
    content.value = f.content
    store.liveContent = f.content
    loaded.value = true
  } catch (e) {
    error.value = errorMessage(e)
  }
  recomputeDirty()
}

function onEdit(v: string) {
  content.value = v
  store.liveContent = v
  recomputeDirty()
}

async function save() {
  if (!dirty.value || !store.selected) return
  const text = content.value
  try {
    await api.saveFile(store.selected, text)
    original.value = text
    recomputeDirty()
    notify('已保存')
    await refreshGit()
  } catch (e) {
    notify(errorMessage(e))
  }
}

watch(() => store.selected, (p) => load(p), { immediate: true })
watch(() => store.fileVersion, () => load(store.selected))

// Unsaved-edit guard: a window close or reload also warns.
function beforeUnload(e: BeforeUnloadEvent) {
  if (store.dirty) e.preventDefault()
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
</script>

<template>
  <div class="editor">
    <div class="toolbar">
      <span class="filepath">{{ store.selected || '未选择文件' }}</span>
      <span v-if="dirty" class="badge">未保存</span>
      <button :disabled="!dirty" @click="save">保存 ⌘S</button>
    </div>
    <div v-if="!store.selected" class="empty muted">从左侧选择文件，或在文件上右键操作</div>
    <div v-else-if="error" class="empty muted pad">
      <p>无法打开：{{ error }}</p>
      <p>该文件在工作区中可能已被删除。可在右侧「Git → 版本」中查看它的历史内容，或右键「回退修改」。</p>
    </div>
    <CodeEditor
      v-else-if="loaded"
      :model-value="content"
      :path="store.selected"
      :dark="store.dark"
      @update:model-value="onEdit"
      @save="save"
    />
  </div>
</template>

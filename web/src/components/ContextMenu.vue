<script setup lang="ts">
import { onMounted, onBeforeUnmount } from 'vue'
import { store, closeMenu, parentOf, type MenuState } from '../store'
import { newFile, newDir, rename, trash, revert } from '../actions'

// Each action captures the target first: closeMenu() clears store.menu.
function act(fn: (m: MenuState) => void | Promise<void>) {
  const m = store.menu
  closeMenu()
  if (m) return fn(m)
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Escape') closeMenu()
}

onMounted(() => window.addEventListener('keydown', onKey))
onBeforeUnmount(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <div v-if="store.menu" class="menu-mask" @mousedown="closeMenu" @contextmenu.prevent="closeMenu">
    <div class="menu" :style="{ left: store.menu.x + 'px', top: store.menu.y + 'px' }" @mousedown.stop>
      <button :disabled="store.menu.ghost" @click="act((m) => newFile(m.isDir ? m.path : parentOf(m.path)))">
        新建文件
      </button>
      <button :disabled="store.menu.ghost" @click="act((m) => newDir(m.isDir ? m.path : parentOf(m.path)))">
        新建文件夹
      </button>
      <hr />
      <button :disabled="store.menu.ghost" @click="act((m) => rename(m.path))">重命名</button>
      <button v-if="store.repo?.isGit" @click="act((m) => revert(m.path))">回退修改</button>
      <button class="danger" :disabled="store.menu.ghost" @click="act((m) => trash(m.path))">
        删除（移到废纸篓）
      </button>
    </div>
  </div>
</template>

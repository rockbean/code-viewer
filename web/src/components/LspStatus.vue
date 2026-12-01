<script setup lang="ts">
import { ref, computed } from 'vue'
import { lspStatus } from '../lsp/status'

// Floating status of the language server for the open file's language, shown at the
// top right of the editor. Only the current language; a click opens the reason and hint.

const open = ref(false)

// States that have a reason worth reading (the hint explains how to fix it).
const actionable = new Set(['missing', 'error', 'crashed', 'unreachable'])

const dot = computed(() => {
  switch (lspStatus.state) {
    case 'connected':
      return 'ok'
    case 'connecting':
    case 'busy':
    case 'limit':
      return 'warn'
    case 'missing':
    case 'error':
    case 'crashed':
    case 'unreachable':
      return 'bad'
    default:
      return 'idle'
  }
})

const label = computed(() => {
  switch (lspStatus.state) {
    case 'unknown': return '检查中'
    case 'ready': return '未启动'
    case 'connecting': return '连接中'
    case 'connected': return '已连接'
    case 'missing': return '未安装'
    case 'busy': return '已被占用'
    case 'limit': return '数量已达上限'
    case 'crashed': return '已暂停'
    case 'unreachable': return '无法访问'
    default: return '错误'
  }
})

function onClick() {
  if (actionable.has(lspStatus.state)) open.value = !open.value
}
</script>

<template>
  <div v-if="lspStatus.lang" class="lsp-status" :class="{ clickable: actionable.has(lspStatus.state) }">
    <button type="button" class="lsp-chip" :title="lspStatus.message" @click="onClick">
      <span class="lsp-dot" :class="dot" />
      <span class="lsp-lang">{{ lspStatus.lang }}</span>
      <span class="lsp-label">{{ label }}</span>
    </button>
    <div v-if="open" class="lsp-detail" role="note">
      <p class="lsp-msg">{{ lspStatus.message }}</p>
      <p v-if="lspStatus.hint" class="lsp-hint">{{ lspStatus.hint }}</p>
    </div>
  </div>
</template>

<style scoped>
/* Top right of the editor column; translucent so the code stays readable behind it. */
.lsp-status {
  position: absolute;
  top: 6px;
  right: 10px;
  z-index: 40;
  display: flex;
  flex-direction: column;
  align-items: flex-end;
  gap: 4px;
  pointer-events: none;
}
.lsp-chip,
.lsp-detail {
  pointer-events: auto;
}
.lsp-chip {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 3px 8px;
  font-size: 12px;
  background: color-mix(in srgb, var(--panel) 70%, transparent);
  border: 1px solid var(--border);
  border-radius: 999px;
  color: var(--text);
  cursor: default;
}
.lsp-status.clickable .lsp-chip {
  cursor: pointer;
}
.lsp-dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: var(--muted);
}
.lsp-dot.ok { background: #3fb950; }
.lsp-dot.warn { background: #d29922; }
.lsp-dot.bad { background: #e5484d; }
.lsp-lang { font-weight: 600; }
.lsp-label { color: var(--muted); }
.lsp-detail {
  max-width: 360px;
  padding: 8px 10px;
  font-size: 12px;
  background: color-mix(in srgb, var(--panel) 85%, transparent);
  border: 1px solid var(--border);
  border-radius: 8px;
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.18);
}
.lsp-msg { margin: 0; }
.lsp-hint {
  margin: 6px 0 0;
  color: var(--muted);
  white-space: pre-wrap;
  font-family: var(--mono);
}
</style>

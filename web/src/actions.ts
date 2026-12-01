import { api } from './api'
import { disposeAllLsp } from './lsp/manager'
import {
  store,
  notify,
  errorMessage,
  joinPath,
  parentOf,
  baseName,
  setDirty,
  selectFile,
  loadRepo,
  refreshGit,
  reveal,
  gitEnabled,
} from './store'

// Discarding unsaved edits needs the user's consent. Returns false to abort.
function confirmDiscard(): boolean {
  if (!store.dirty) return true
  if (!window.confirm('当前文件有未保存的修改，继续会丢失这些修改。确定继续？')) return false
  setDirty(false)
  return true
}

function affects(p: string, target: string): boolean {
  return p === target || p.startsWith(target + '/')
}

function promptName(message: string, initial: string): string {
  const v = window.prompt(message, initial)?.trim() ?? ''
  if (v.includes('/')) {
    notify('名称不能包含 /')
    return ''
  }
  return v
}

async function afterFsChange() {
  store.treeVersion++
  store.fileVersion++
  await refreshGit()
}

async function fsOp(action: string, path: string, newPath: string, done: string): Promise<boolean> {
  if (!confirmDiscard()) return false
  let ok = false
  try {
    await api.fs(action, path, newPath)
    notify(done, 'info')
    ok = true
  } catch (e) {
    notify(errorMessage(e))
  }
  await afterFsChange()
  return ok
}

export async function newFile(dir: string) {
  const name = promptName('新文件名', '')
  if (!name) return
  const path = joinPath(dir, name)
  if (await fsOp('create_file', path, '', '已创建文件')) {
    reveal(dir)
    selectFile(path)
  }
}

export async function newDir(dir: string) {
  const name = promptName('新文件夹名', '')
  if (!name) return
  if (await fsOp('create_dir', joinPath(dir, name), '', '已创建文件夹')) reveal(dir)
}

export async function rename(path: string) {
  const oldName = baseName(path)
  const name = promptName('新名称', oldName)
  if (!name || name === oldName) return
  const to = joinPath(parentOf(path), name)
  const ok = await fsOp('rename', path, to, '已重命名')
  if (!ok) return
  if (affects(store.selected, path)) store.selected = to + store.selected.slice(path.length)
  if (affects(store.selectedDir, path)) store.selectedDir = to + store.selectedDir.slice(path.length)
  store.cursor = null
}

export async function trash(path: string) {
  if (!window.confirm(`移到废纸篓：${path}？`)) return
  const ok = await fsOp('trash', path, '', '已移到废纸篓')
  if (!ok) return
  if (affects(store.selected, path)) store.selected = ''
  if (affects(store.selectedDir, path)) store.selectedDir = ''
  store.cursor = null
}

export async function revert(path: string) {
  if (!gitEnabled()) {
    notify('此目录不是 git 仓库，无法回退')
    return
  }
  const msg =
    `回退 ${path}？\n` +
    '已跟踪的文件会恢复到 HEAD，未提交的修改将丢失；\n' +
    '不在 HEAD 中的新文件会移到废纸篓。'
  if (!window.confirm(msg)) return
  await fsOp('revert', path, '', '已回退')
}

export async function openRepo() {
  const current = store.repo?.root ?? ''
  const p = window.prompt('本地 Git 仓库目录（绝对路径，可用 ~）', current)?.trim()
  if (!p) return
  if (store.dirty && !window.confirm('当前文件有未保存的修改，切换目录会丢失。确定切换？')) return
  try {
    await api.openRepo(p)
    disposeAllLsp()
  } catch (e) {
    notify(errorMessage(e))
    return
  }
  store.selected = ''
  await loadRepo()
  // A warning raised while opening stays on screen; do not replace it with the info line.
  if (!store.repo?.warning) {
    notify(store.repo?.isGit ? '已打开仓库' : '已打开普通文件夹（非 git 仓库，git 功能已关闭）', 'info')
  }
}

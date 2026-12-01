import { LSPClient, LSPPlugin, Workspace, type WorkspaceFile } from '@codemirror/lsp-client'
import type { Extension } from '@codemirror/state'
import { EditorView, keymap, type ViewUpdate } from '@codemirror/view'
import { store, notify } from '../store'
import { openTransport, type CvError, type CvTransport } from './transport'
import { langForPath } from './lang'
import { setLspState, lspStatus } from './status'
import { gotoDefinition, findReferences, closeRefPanel } from './nav'

// One LSP client per language, shared by every editor of that language. The backend
// allows one session per language, so this module is the only place that opens one.
interface Entry {
  client: LSPClient
  transport: CvTransport
}

const entries = new Map<string, Entry>()
let timer: number | undefined

type Update = ReturnType<Workspace['syncFiles']>[number]

// The library's own default workspace is not exported, so the minimal version lives here.
// It tracks the open files and reports unsynced edits to the client.
class CvWorkspace extends Workspace {
  files: WorkspaceFile[] = []

  openFile(uri: string, languageId: string, view: EditorView) {
    const existing = this.files.find((f) => f.uri === uri)
    if (existing) {
      existing.getView = () => view
      return
    }
    const file: WorkspaceFile = {
      uri,
      languageId,
      version: 0,
      doc: view.state.doc,
      getView: () => view,
    }
    this.files.push(file)
    // Before initialization completes, the library sends didOpen for all files itself.
    if (this.client.serverCapabilities) this.client.didOpen(file)
  }

  closeFile(uri: string, view: EditorView) {
    const file = this.files.find((f) => f.uri === uri)
    if (!file || file.getView() !== view) return
    this.files = this.files.filter((f) => f !== file)
    if (this.client.serverCapabilities) this.client.didClose(uri)
  }

  syncFiles(): readonly Update[] {
    const out: Update[] = []
    for (const file of this.files) {
      const view = file.getView()
      const plugin = view ? LSPPlugin.get(view) : null
      if (!view || !plugin) continue
      const changes = plugin.unsyncedChanges
      if (!changes.empty) {
        out.push({ changes, file, prevDoc: file.doc })
        file.doc = view.state.doc
        file.version++
        plugin.clear()
      }
    }
    return out
  }
}

const WARNING_CODES = new Set(['missing', 'busy', 'limit'])

function reportError(e: CvError) {
  const msg = e.hint ? `${e.message}：${e.hint}` : e.message
  // The status panel shows the same reason, so the two never disagree.
  const state = e.code === 'missing' ? 'missing' : e.code === 'busy' ? 'busy' : e.code === 'limit' ? 'limit' : e.code === 'crashed' ? 'crashed' : 'error'
  setLspState(lspStatus.lang, state, e.message, e.hint ?? '')
  notify(msg, WARNING_CODES.has(e.code) ? 'warning' : 'error')
}

export function fileURI(abs: string): string {
  return 'file://' + abs.split('/').map(encodeURIComponent).join('/')
}

function startTimer() {
  if (timer !== undefined) return
  // Unsaved edits reach the server every 300 ms, so a jump sees what the editor shows.
  timer = window.setInterval(() => {
    for (const { client } of entries.values()) {
      if (client.serverCapabilities) client.sync()
    }
  }, 300)
}

// One client per language and workspace root. The key is "lang|root", so two build roots
// of the same language (for example two Xcode projects in one repository) do not share a server.
function clientKey(lang: string, root: string): string {
  return `${lang}|${root}`
}

function ensure(lang: string, root: string): Entry {
  const key = clientKey(lang, root)
  const have = entries.get(key)
  if (have) return have
  setLspState(lang, 'connecting', '连接中…')
  const absRoot = root ? `${store.repo?.root ?? ''}/${root}` : (store.repo?.root ?? '')
  const transport: CvTransport = openTransport(
    lang,
    root,
    reportError,
    () => {
      // The socket closed (server exited, repository changed, or refused). Forget the
      // entry so the next file of this language starts a fresh session.
      if (entries.get(key)?.transport === transport) entries.delete(key)
      client.disconnect()
    },
  )
  const client = new LSPClient({
    rootUri: fileURI(absRoot),
    timeout: 10000,
    workspace: (c) => new CvWorkspace(c),
    notificationHandlers: {
      // gopls reports loading progress and logs as window messages. They are noise for a
      // reader, so they go to the console instead of a dialog.
      'window/showMessage': (_c, params) => {
        console.debug('[lsp]', params)
        return true
      },
      'window/logMessage': (_c, params) => {
        console.debug('[lsp]', params)
        return true
      },
    },
  })
  client.connect(transport)
  void client.initializing.then(() => setLspState(lang, 'connected', '已连接'))
  // A file opened before the handshake finished was not sent to the server: openFile
  // only sends didOpen once serverCapabilities is set. Send those now, once the server is ready.
  void client.initializing.then(() => {
    const ws = client.workspace as CvWorkspace
    for (const f of ws.files) {
      client.didOpen(f)
    }
  })
  const entry: Entry = { client, transport }
  entries.set(key, entry)
  startTimer()
  return entry
}

// The extension an editor needs for its file: the LSP plugin, F12 and Shift+F12.
// Returns nothing for languages without a server, or when no repository is open.
export function lspExtension(path: string, root: string): Extension {
  const info = langForPath(path)
  if (!info || !store.repo) return []
  const entry = ensure(info.key, root)
  const uri = fileURI(`${store.repo.root}/${path}`)
  return [
    entry.client.plugin(uri, info.languageId),
    // The floating result panel may point at old text after an edit, so it closes.
    EditorView.updateListener.of((u: ViewUpdate) => {
      if (u.docChanged) closeRefPanel()
    }),
    keymap.of([
      {
        key: 'F12',
        run: (view) => {
          void gotoDefinition(view)
          return true
        },
      },
      {
        key: 'Shift-F12',
        run: (view) => {
          void findReferences(view)
          return true
        },
      },
    ]),
  ]
}

// Closes every session. Called when the repository changes, since the server stops its processes then.
export function disposeAllLsp() {
  for (const { client, transport } of entries.values()) {
    client.disconnect()
    transport.close()
  }
  entries.clear()
  window.clearInterval(timer)
  timer = undefined
}

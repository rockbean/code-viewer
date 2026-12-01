import { LSPClient, LSPPlugin, Workspace, type WorkspaceFile } from '@codemirror/lsp-client'
import type { Extension } from '@codemirror/state'
import { EditorView, keymap, type ViewUpdate } from '@codemirror/view'
import { store, notify } from '../store'
import { openTransport, type CvError, type CvTransport } from './transport'
import { langForPath } from './lang'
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
        console.debug('[lsp] syncFiles', { uri: file.uri, oldVersion: file.version, newVersion: file.version + 1, chars: view.state.doc.length })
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

function ensure(lang: string): Entry {
  const have = entries.get(lang)
  if (have) return have
  const root = store.repo?.root ?? ''
  const transport: CvTransport = openTransport(
    lang,
    reportError,
    () => {
      // The socket closed (server exited, repository changed, or refused). Forget the
      // entry so the next file of this language starts a fresh session.
      if (entries.get(lang)?.transport === transport) entries.delete(lang)
      client.disconnect()
    },
  )
  const client = new LSPClient({
    rootUri: fileURI(root),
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
  console.debug('[lsp] connect', { lang })
  const entry: Entry = { client, transport }
  entries.set(lang, entry)
  startTimer()
  return entry
}

// The extension an editor needs for its file: the LSP plugin, F12 and Shift+F12.
// Returns nothing for languages without a server, or when no repository is open.
export function lspExtension(path: string): Extension {
  const info = langForPath(path)
  if (!info || !store.repo) return []
  const entry = ensure(info.key)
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

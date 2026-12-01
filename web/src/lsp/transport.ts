import type { Transport } from '@codemirror/lsp-client'
import { authToken } from '../auth'

// A WebSocket to /api/lsp that speaks the Transport interface of @codemirror/lsp-client:
// one JSON message per text frame, no LSP headers. Messages sent before the socket
// opens are queued, because the library starts the initialize handshake at once.

export interface CvError {
  code: string
  message: string
  hint?: string
}

export type CvTransport = Transport & { close(): void }

export function openTransport(
  lang: string,
  root: string,
  onError: (e: CvError) => void,
  onClose: () => void,
): CvTransport {
  const handlers = new Set<(value: string) => void>()
  const queue: string[] = []
  const proto = location.protocol === 'https:' ? 'wss' : 'ws'
  const tok = authToken()
  const query = `lang=${encodeURIComponent(lang)}&root=${encodeURIComponent(root)}${tok ? `&token=${encodeURIComponent(tok)}` : ''}`
  const ws = new WebSocket(`${proto}://${location.host}/api/lsp?${query}`)
  let open = false
  let closed = false

  ws.onopen = () => {
    open = true
    for (const m of queue.splice(0)) ws.send(m)
  }

  ws.onmessage = (ev: MessageEvent) => {
    const text = typeof ev.data === 'string' ? ev.data : ''
    // Debug: the server's replies and errors, with the id they answer.
    // The backend reports its own failures as {"cvError": {...}}. They never reach the library.
    if (text.startsWith('{"cvError"')) {
      try {
        onError((JSON.parse(text) as { cvError: CvError }).cvError)
      } catch {
        onError({ code: 'error', message: '语言服务器连接出错' })
      }
      return
    }
    for (const h of handlers) h(text)
  }

  ws.onclose = () => {
    if (closed) return
    closed = true
    onClose()
  }

  return {
    send(message: string) {
      if (closed) throw new Error('语言服务器连接已关闭')
      // Debug: show outgoing sync and lookup messages, so the edit that reaches gopls can be checked.
      if (/textDocument\/(didChange|didOpen|references|definition)/.test(message)) {
      }
      if (open) ws.send(message)
      else queue.push(message)
    },
    subscribe(handler) {
      handlers.add(handler)
    },
    unsubscribe(handler) {
      handlers.delete(handler)
    },
    close() {
      if (closed) return
      closed = true
      ws.close(1000)
    },
  }
}

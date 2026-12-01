// Access token for a server that listens beyond this machine. The token comes once in the
// page address (?token=...), is kept for this browser tab, and is removed from the address
// bar. Requests to /api send it as a Bearer header; the LSP WebSocket sends it as a query
// parameter, because browsers cannot set headers on WebSockets.
const KEY = 'cv-token'

export function initAuth() {
  const url = new URL(location.href)
  const t = url.searchParams.get('token')
  if (t) {
    sessionStorage.setItem(KEY, t)
    url.searchParams.delete('token')
    history.replaceState(null, '', url.pathname + url.search + url.hash)
  }
}

export function authToken(): string {
  return sessionStorage.getItem(KEY) ?? ''
}

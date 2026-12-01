import { reactive } from 'vue'
import { api } from '../api'

// Connection state of the language server for the open file's language. Only the
// current language is shown. It is checked once when a file opens, then updated by
// the connection itself. States match docs/design/code-navigation.md.

export type LspState =
  | 'unknown'
  | 'ready'
  | 'connecting'
  | 'connected'
  | 'missing'
  | 'busy'
  | 'limit'
  | 'crashed'
  | 'error'
  | 'unreachable' // the request was refused: not this machine, or a bad token

export interface LspStatus {
  lang: string
  root: string // workspace root the server would run in (repository-relative, "" = repository)
  state: LspState
  message: string
  hint: string
}

export const lspStatus = reactive<LspStatus>({
  lang: '',
  root: '',
  state: 'unknown',
  message: '',
  hint: '',
})

// Matches the server's state strings. Unknown strings fall back to 'error'.
const KNOWN = new Set<LspState>(['ready', 'connecting', 'connected', 'missing', 'busy', 'limit', 'crashed', 'error'])

// Checks the language once. The server answers without starting a process.
export async function checkLang(lang: string, path: string) {
  lspStatus.lang = lang
  lspStatus.root = ''
  lspStatus.state = 'unknown'
  lspStatus.message = '检查中…'
  lspStatus.hint = ''
  try {
    const r = await api.lspStatus(lang, path)
    if (lspStatus.lang !== lang) return // the file changed while checking
    lspStatus.root = r.root ?? ''
    lspStatus.state = KNOWN.has(r.state as LspState) ? (r.state as LspState) : 'error'
    lspStatus.message = r.message
    lspStatus.hint = r.hint ?? ''
  } catch (e) {
    if (lspStatus.lang !== lang) return
    const msg = e instanceof Error ? e.message : String(e)
    // A refused request is not a broken server: the address or token is wrong.
    if (msg.includes('令牌') || msg.includes('来源')) {
      lspStatus.state = 'unreachable'
      lspStatus.message = msg
      lspStatus.hint = '请用启动时输出的地址打开（带 ?token= 的链接），或确认服务是本机地址'
    } else {
      lspStatus.state = 'error'
      lspStatus.message = msg
      lspStatus.hint = ''
    }
  }
}

// Called by the connection code. Only updates the state if it belongs to the current language.
export function setLspState(lang: string, state: LspState, message: string, hint = '') {
  if (lspStatus.lang !== lang) return
  lspStatus.state = state
  lspStatus.message = message
  lspStatus.hint = hint
}

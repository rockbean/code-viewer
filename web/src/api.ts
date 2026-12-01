import { authToken } from './auth'
export interface TreeEntry {
  name: string
  path: string
  isDir: boolean
}

export interface FileContent {
  path: string
  content: string
  size: number
}

export interface Change {
  path: string
  index: string
  worktree: string
}

export interface Status {
  branch: string
  changes: Change[]
}

export interface Commit {
  hash: string
  short: string
  author: string
  date: string
  subject: string
}

export interface RepoInfo {
  root: string
  branch: string
  hasCommits: boolean
  isGit: boolean
  warning?: string
}

export interface ShowResult {
  exists: boolean
  path: string
  rev: string
  content?: string
}

export interface CommitFile {
  status: string
  path: string
  oldPath?: string
}

export interface CommitDetail {
  hash: string
  short: string
  author: string
  date: string
  subject: string
  body: string
  files: CommitFile[]
  diff: string
}

export interface FilesResponse {
  entries: { path: string; isDir: boolean }[]
  truncated: boolean
}

// One content-search hit. Before and after are already cut to 40 characters.
export interface SearchHit {
  path: string
  line: number
  col: number
  before: string
  match: string
  after: string
}

export interface SearchResponse {
  results: SearchHit[]
  truncated: boolean
}

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers)
  const t = authToken()
  if (t) headers.set('Authorization', `Bearer ${t}`)
  const res = await fetch(url, { ...init, headers })
  const body = await res.json().catch(() => ({}))
  if (!res.ok) {
    if (res.status === 401) throw new Error('访问令牌无效或未提供，请使用启动时设置的 ?token= 地址打开')
    throw new Error(body.error || res.statusText)
  }
  return body as T
}

function post(method: 'POST' | 'PUT', data: unknown): RequestInit {
  return {
    method,
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(data),
  }
}

const q = (v: string) => encodeURIComponent(v)

export const api = {
  repo: () => call<RepoInfo>('/api/repo'),
  openRepo: (path: string) => call<RepoInfo>('/api/repo', post('POST', { path })),
  tree: (path = '') => call<TreeEntry[]>(`/api/tree?path=${q(path)}`),
  readFile: (path: string) => call<FileContent>(`/api/file?path=${q(path)}`),
  saveFile: (path: string, content: string) =>
    call<{ status: string }>('/api/file', post('PUT', { path, content })),
  fs: (action: string, path: string, newPath = '') =>
    call<{ status: string }>('/api/fs', post('POST', { action, path, newPath })),
  show: (rev: string, path: string) =>
    call<ShowResult>(`/api/show?rev=${q(rev)}&path=${q(path)}`),
  revs: (path: string) => call<Record<string, boolean>>(`/api/revs?path=${q(path)}`),
  diffRevWorktree: (rev: string, path: string) =>
    call<{ diff: string }>(`/api/diff?mode=revworktree&from=${q(rev)}&path=${q(path)}`),
  diffCommit: (hash: string, path: string) =>
    call<{ diff: string }>(`/api/diff?mode=commit&from=${q(hash)}&path=${q(path)}`),
  commitDetail: (hash: string, path = '') =>
    call<CommitDetail>(`/api/commit-detail?hash=${q(hash)}${path ? `&path=${q(path)}` : ''}`),
  status: () => call<Status>('/api/status'),
  lspStatus: (lang: string, path: string) =>
    call<{ root: string; state: string; message: string; hint?: string }>(`/api/lsp/status?lang=${q(lang)}&path=${q(path)}`),
  files: (dirs: boolean) => call<FilesResponse>(`/api/files?dirs=${dirs ? '1' : '0'}`),
  search: (p: { q: string; regex: boolean; caseSensitive: boolean; word: boolean }) =>
    call<SearchResponse>(
      '/api/search?' +
        new URLSearchParams({ q: p.q, regex: p.regex ? '1' : '0', case: p.caseSensitive ? '1' : '0', word: p.word ? '1' : '0' }).toString(),
    ),
  log: (n = 100, path = '') =>
    call<Commit[]>(`/api/log?n=${n}${path ? `&path=${q(path)}` : ''}`),
  stage: (action: 'stage' | 'unstage', paths: string[]) =>
    call<{ status: string }>('/api/stage', post('POST', { action, paths })),
  commit: (message: string) => call<{ output: string }>('/api/commit', post('POST', { message })),
}

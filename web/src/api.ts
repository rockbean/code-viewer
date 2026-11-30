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

async function call<T>(url: string, init?: RequestInit): Promise<T> {
  const res = await fetch(url, init)
  const body = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(body.error || res.statusText)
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
  log: (n = 100, path = '') =>
    call<Commit[]>(`/api/log?n=${n}${path ? `&path=${q(path)}` : ''}`),
  stage: (action: 'stage' | 'unstage', paths: string[]) =>
    call<{ status: string }>('/api/stage', post('POST', { action, paths })),
  commit: (message: string) => call<{ output: string }>('/api/commit', post('POST', { message })),
}

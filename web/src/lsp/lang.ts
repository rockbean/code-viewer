// Maps a file to its language server key (must match server/lsp_whitelist.go) and to
// the LSP languageId sent in textDocument/didOpen.
export interface LangInfo {
  key: string
  languageId: string
}

const BY_EXT: Record<string, LangInfo> = {
  go: { key: 'go', languageId: 'go' },
  ts: { key: 'typescript', languageId: 'typescript' },
  mts: { key: 'typescript', languageId: 'typescript' },
  cts: { key: 'typescript', languageId: 'typescript' },
  tsx: { key: 'typescript', languageId: 'typescriptreact' },
  js: { key: 'javascript', languageId: 'javascript' },
  mjs: { key: 'javascript', languageId: 'javascript' },
  cjs: { key: 'javascript', languageId: 'javascript' },
  jsx: { key: 'javascript', languageId: 'javascriptreact' },
  c: { key: 'c', languageId: 'c' },
  // Headers are parsed as C++: the C++ parts of a mixed project resolve, and plain C
  // headers still read fine as C++. A pure C project may see occasional misses.
  h: { key: 'cpp', languageId: 'cpp' },
  cc: { key: 'cpp', languageId: 'cpp' },
  cpp: { key: 'cpp', languageId: 'cpp' },
  cxx: { key: 'cpp', languageId: 'cpp' },
  hpp: { key: 'cpp', languageId: 'cpp' },
  hh: { key: 'cpp', languageId: 'cpp' },
  hxx: { key: 'cpp', languageId: 'cpp' },
  m: { key: 'objc', languageId: 'objective-c' },
  mm: { key: 'objcpp', languageId: 'objective-cpp' },
  swift: { key: 'swift', languageId: 'swift' },
  rs: { key: 'rust', languageId: 'rust' },
  java: { key: 'java', languageId: 'java' },
}

export function langForPath(path: string): LangInfo | null {
  const name = path.slice(path.lastIndexOf('/') + 1)
  const dot = name.lastIndexOf('.')
  if (dot < 0) return null
  return BY_EXT[name.slice(dot + 1).toLowerCase()] ?? null
}

// LSP status for the panel. Read-only: it never starts a process.
package main

import (
	"errors"
	"net/http"
)

// lspStatus is the answer for the status panel.
type lspStatus struct {
	Root    string `json:"root"`
	State   string `json:"state"`
	Message string `json:"message"`
	Hint    string `json:"hint,omitempty"`
}

// lspCheck decides the state of a language in one workspace root, without starting its
// server. The checks run in the same order as the attach path.
func lspCheck(lang, root string) lspStatus {
	spec, ok := lspWhitelist[lang]
	if !ok {
		return lspStatus{State: "error", Message: "不支持的语言：" + lang}
	}
	if _, err := lspLookPath(spec.name); err != nil {
		return lspStatus{State: "missing", Message: spec.name + " 未安装", Hint: spec.hint}
	}
	key := lspKey(lang, root)
	lspMu.Lock()
	defer lspMu.Unlock()
	if lspCrashes[key] >= lspCrashLimit {
		return lspStatus{State: "crashed", Message: "语言服务器反复崩溃，已暂停", Hint: "约一分钟后再试；若持续出现，请检查该语言服务器的安装与运行环境"}
	}
	if p := lspProcs[key]; p != nil && p.attached && !p.hasExited() {
		return lspStatus{State: "connected", Message: spec.name + " 已连接"}
	}
	if p := lspProcs[key]; p != nil && !p.hasExited() {
		return lspStatus{State: "ready", Message: spec.name + " 可以启动"}
	}
	if len(lspProcs) >= lspMaxProcs {
		return lspStatus{State: "limit", Message: "语言服务器数量已达上限", Hint: "关闭不用的语言的编辑页后重试"}
	}
	return lspStatus{State: "ready", Message: spec.name + " 可以启动"}
}

// handleLSPStatus answers the status panel for the file in ?path=. It returns the
// workspace root the file's server would use, along with the state.
func handleLSPStatus(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	// Same-origin GET requests carry no Origin header, so a missing Origin is accepted here.
	// The Host check and the token still apply to every request. WebSocket connections
	// always send Origin from a browser, and their check stays strict (lsp_ws.go).
	origin := r.Header.Get("Origin")
	if !allowedHost(r.Host) || (origin != "" && !allowedOrigin(origin, r.Host)) {
		fail(w, http.StatusForbidden, errors.New("请求来源不被允许"))
		return
	}
	q := r.URL.Query()
	lang := q.Get("lang")
	root := lspRootFor(lang, q.Get("path"))
	st := lspCheck(lang, root)
	st.Root = root
	writeJSON(w, http.StatusOK, st)
}

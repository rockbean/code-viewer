// WebSocket endpoint for one language server session (/api/lsp?lang=...&root=...).
// Each text message is one JSON-RPC message, in either direction.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sync"

	"github.com/coder/websocket"
)

const lspMaxMessage = 16 << 20

// isLocalName reports whether a host[:port] names this machine.
func isLocalName(hostport string) bool {
	u, err := url.Parse("http://" + hostport)
	if err != nil {
		return false
	}
	h := u.Hostname()
	return h == "127.0.0.1" || h == "localhost" || h == "::1"
}

// localOrigin reports whether a browser Origin is an http page on this machine.
func localOrigin(origin string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "http" {
		return false
	}
	return isLocalName(u.Host)
}

// cvErrorMessage is sent to the browser before the connection closes, so the
// page can show the reason.
func cvErrorMessage(err error) []byte {
	le := &lspError{code: "error", message: err.Error()}
	var e *lspError
	if errors.As(err, &e) {
		le = e
	}
	out, _ := json.Marshal(map[string]any{"cvError": map[string]any{"code": le.code, "message": le.message, "hint": le.hint}})
	return out
}

// handleLSP upgrades to a WebSocket that carries one language server session.
func handleLSP(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	if !allowedHost(r.Host) || !allowedOrigin(r.Header.Get("Origin"), r.Host) {
		fail(w, http.StatusForbidden, errors.New("请求来源不被允许"))
		return
	}
	q := r.URL.Query()
	lang := q.Get("lang")
	if _, ok := lspWhitelist[lang]; !ok {
		fail(w, http.StatusBadRequest, errors.New("不支持的语言"))
		return
	}
	root, err := sessionRoot(q.Get("root"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	p, attachErr := lspAttach(lang, root)

	// The origin was checked above, so the library's own origin check is turned off.
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		if p != nil {
			lspDetach(p)
		}
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(lspMaxMessage)

	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var wmu sync.Mutex
	send := func(b []byte) error {
		wmu.Lock()
		defer wmu.Unlock()
		return conn.Write(ctx, websocket.MessageText, b)
	}

	if attachErr != nil {
		_ = send(cvErrorMessage(attachErr))
		_ = conn.Close(websocket.StatusPolicyViolation, "")
		return
	}
	defer lspDetach(p)

	repo := currentRepo()

	// Server to browser.
	go func() {
		for {
			select {
			case body := <-p.out:
				fwd, reply, drop := serverMessageAction(body, repo)
				if reply != nil {
					_ = p.writeFrame(reply)
					continue
				}
				if drop {
					continue
				}
				if err := send(fwd); err != nil {
					cancel()
					return
				}
			case <-p.exited:
				_ = send(cvErrorMessage(&lspError{code: "exited", message: "语言服务器已退出", hint: p.stderr.String()}))
				cancel()
				return
			case <-ctx.Done():
				return
			}
		}
	}()

	// Browser to server. The session's workspace root is pinned in initialize.
	for {
		_, data, err := conn.Read(ctx)
		if err != nil {
			return
		}
		out, reply, err := prepareClientMessage(data, repo, p.absRoot)
		if err != nil {
			if reply != nil {
				_ = send(reply)
			}
			continue
		}
		if err := p.writeFrame(out); err != nil {
			return
		}
	}
}

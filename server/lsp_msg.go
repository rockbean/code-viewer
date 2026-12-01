// LSP message checks: only file:// addresses inside the repository reach the server,
// results are filtered the same way, and server requests are answered by the backend.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"path/filepath"
	"strings"
)

// uriKeys are the JSON fields that carry a document or folder address.
var uriKeys = []string{"uri", "targetUri", "rootUri"}

// fileURI turns an absolute path into a file:// address.
func fileURI(p string) string {
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(p)}).String()
}

// resolvePath resolves symlinks in the longest existing prefix of p. A file that
// does not exist yet (a new file) still resolves against its real parent folder.
func resolvePath(p string) (string, error) {
	rest := ""
	cur := p
	for {
		if r, err := filepath.EvalSymlinks(cur); err == nil {
			if rest == "" {
				return r, nil
			}
			return filepath.Join(r, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", errors.New("无法解析路径")
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// validateURI accepts only file:// addresses inside root, after symlinks are
// resolved, so a link that points outside is refused. The .git folder is refused too.
func validateURI(raw, root string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "file" {
		return errors.New("只允许 file:// 地址")
	}
	p := filepath.Clean(u.Path)
	if !filepath.IsAbs(p) {
		return errors.New("路径必须是绝对路径")
	}
	resolved, err := resolvePath(p)
	if err != nil {
		return err
	}
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(rootResolved, resolved)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("路径在仓库之外")
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if part == ".git" {
			return errors.New("不允许访问 .git")
		}
	}
	return nil
}

// checkURIs returns an error if any address anywhere in v fails validateURI.
func checkURIs(v any, root string) error {
	switch t := v.(type) {
	case map[string]any:
		for _, k := range uriKeys {
			if s, ok := t[k].(string); ok {
				if err := validateURI(s, root); err != nil {
					return err
				}
			}
		}
		for _, e := range t {
			if err := checkURIs(e, root); err != nil {
				return err
			}
		}
	case []any:
		for _, e := range t {
			if err := checkURIs(e, root); err != nil {
				return err
			}
		}
	}
	return nil
}

// filterLocations drops Location and LocationLink entries whose address is outside root.
// The bool is false when v itself is such an entry.
func filterLocations(v any, root string) (any, bool) {
	switch t := v.(type) {
	case []any:
		out := make([]any, 0, len(t))
		for _, e := range t {
			if ne, ok := filterLocations(e, root); ok {
				out = append(out, ne)
			}
		}
		return out, true
	case map[string]any:
		for _, k := range uriKeys {
			if s, ok := t[k].(string); ok && validateURI(s, root) != nil {
				return nil, false
			}
		}
		for k, e := range t {
			if ne, ok := filterLocations(e, root); ok {
				t[k] = ne
			} else {
				delete(t, k)
			}
		}
		return t, true
	}
	return v, true
}

// decodeJSON parses one JSON object, keeping numbers exact.
func decodeJSON(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("消息不是 JSON 对象")
	}
	return m, nil
}

// pinRoot makes the repository the only workspace the server can see, whatever the browser sent.
func pinRoot(msg map[string]any, root string) {
	params, ok := msg["params"].(map[string]any)
	if !ok {
		params = map[string]any{}
		msg["params"] = params
	}
	uri := fileURI(root)
	params["rootUri"] = uri
	params["rootPath"] = root
	params["workspaceFolders"] = []any{map[string]any{"uri": uri, "name": filepath.Base(root)}}
}

// errorReply builds a JSON-RPC error response for a request id.
func errorReply(id any, code int, message string) []byte {
	out, _ := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"error":   map[string]any{"code": code, "message": message},
	})
	return out
}

// serverRequestReply answers a request the server made to the backend. The browser
// never sees these. Editing files is refused.
func serverRequestReply(method string, id any, params any) []byte {
	var result any
	switch method {
	case "workspace/applyEdit":
		result = map[string]any{"applied": false, "failureReason": "code-viewer 不允许语言服务器修改文件"}
	case "workspace/configuration":
		n := 0
		if p, ok := params.(map[string]any); ok {
			if items, ok := p["items"].([]any); ok {
				n = len(items)
			}
		}
		result = make([]any, n)
	}
	out, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "result": result})
	return out
}

// prepareClientMessage checks one message from the browser before it reaches the server.
// It returns the bytes to send, or an error reply for the browser when the message has an id.
func prepareClientMessage(raw []byte, repoRoot, sessionRoot string) ([]byte, []byte, error) {
	msg, err := decodeJSON(raw)
	if err != nil {
		return nil, nil, errors.New("非法的 JSON-RPC 消息")
	}
	if method, _ := msg["method"].(string); method == "initialize" {
		pinRoot(msg, sessionRoot)
	}
	if err := checkURIs(msg["params"], repoRoot); err != nil {
		if id, ok := msg["id"]; ok {
			return nil, errorReply(id, -32602, err.Error()), err
		}
		return nil, nil, err
	}
	out, err := json.Marshal(msg)
	if err != nil {
		return nil, nil, err
	}
	return out, nil, nil
}

// serverMessageAction decides what happens to one message from the server.
// It returns the bytes to forward to the browser, a reply the backend must send
// back to the server, and whether the message is dropped.
func serverMessageAction(raw []byte, root string) ([]byte, []byte, bool) {
	msg, err := decodeJSON(raw)
	if err != nil {
		return nil, nil, true
	}
	method, hasMethod := msg["method"].(string)
	id, hasID := msg["id"]
	if hasMethod && hasID {
		return nil, serverRequestReply(method, id, msg["params"]), true
	}
	if hasMethod {
		if checkURIs(msg["params"], root) != nil {
			return nil, nil, true
		}
		return raw, nil, false
	}
	res, ok := msg["result"]
	if !ok {
		return raw, nil, false
	}
	// The reply to the backend's own shutdown request is not for the browser.
	if id, _ := msg["id"].(string); id == "cv-shutdown" {
		return nil, nil, true
	}
	filtered, keep := filterLocations(res, root)
	if !keep {
		filtered = nil
	}
	msg["result"] = filtered
	out, err := json.Marshal(msg)
	if err != nil {
		return nil, nil, true
	}
	return out, nil, false
}

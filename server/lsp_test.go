package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestMain doubles as the fake language server. The tests start this same binary
// with CV_FAKE_LSP=1, and it then speaks LSP over stdio instead of running tests.
func TestMain(m *testing.M) {
	if os.Getenv("CV_FAKE_LSP") == "1" {
		runFakeLSP()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func runFakeLSP() {
	in := bufio.NewReader(os.Stdin)
	out := bufio.NewWriter(os.Stdout)
	send := func(v map[string]any) {
		b, _ := json.Marshal(v)
		_ = encodeFrame(out, b)
		_ = out.Flush()
	}
	root := ""
	for {
		body, err := decodeFrame(in)
		if err != nil {
			return
		}
		var m map[string]any
		_ = json.Unmarshal(body, &m)
		method, _ := m["method"].(string)
		id := m["id"]
		if method == "" && id == "edit1" {
			send(map[string]any{"jsonrpc": "2.0", "method": "fake/gotEdit", "params": m["result"]})
			continue
		}
		switch method {
		case "initialize":
			params, _ := m["params"].(map[string]any)
			root, _ = params["rootUri"].(string)
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": map[string]any{"echoRoot": root}})
		case "textDocument/definition":
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": []any{
				map[string]any{"uri": root + "/a.go"},
				map[string]any{"uri": "file:///etc/hosts"},
			}})
		case "textDocument/hover":
			send(map[string]any{"jsonrpc": "2.0", "id": "edit1", "method": "workspace/applyEdit", "params": map[string]any{}})
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": nil})
		case "crash":
			os.Exit(3)
		case "shutdown":
			send(map[string]any{"jsonrpc": "2.0", "id": id, "result": nil})
		case "exit":
			os.Exit(0)
		default:
			if id != nil {
				send(map[string]any{"jsonrpc": "2.0", "id": id, "result": nil})
			}
		}
	}
}

// mustJSON marshals a value that is known to be valid.
func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

func TestValidateURI(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "link")); err != nil {
		t.Fatal(err)
	}
	type tc struct {
		name string
		uri  string
		ok   bool
	}
	cases := []tc{
		{"inside", fileURI(filepath.Join(root, "a.go")), true},
		{"new file inside", fileURI(filepath.Join(root, "new", "b.go")), true},
		{"outside", "file:///etc/hosts", false},
		{"symlink escape", fileURI(filepath.Join(root, "link", "x.go")), false},
		{"git folder", fileURI(filepath.Join(root, ".git", "config")), false},
		{"not file scheme", "https://example.com/a.go", false},
	}
	for _, c := range cases {
		err := validateURI(c.uri, root)
		if (err == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, err, c.ok)
		}
	}
}

func TestPrepareRejectsOutsideDocument(t *testing.T) {
	root := t.TempDir()
	raw := []byte(`{"jsonrpc":"2.0","id":9,"method":"textDocument/didOpen","params":{"textDocument":{"uri":"file:///etc/hosts"}}}`)
	out, reply, err := prepareClientMessage(raw, root, root)
	if err == nil || out != nil {
		t.Fatalf("expected rejection, got out=%s err=%v", out, err)
	}
	if !bytes.Contains(reply, []byte(`"id":9`)) || !bytes.Contains(reply, []byte(`"error"`)) {
		t.Errorf("reply = %s, want an error reply for id 9", reply)
	}
}

func TestServerNotificationOutsideDropped(t *testing.T) {
	root := t.TempDir()
	raw := []byte(`{"jsonrpc":"2.0","method":"textDocument/publishDiagnostics","params":{"uri":"file:///etc/hosts","diagnostics":[]}}`)
	_, reply, drop := serverMessageAction(raw, root)
	if !drop || reply != nil {
		t.Errorf("drop=%v reply=%s, want drop", drop, reply)
	}
}

func TestFilterLocations(t *testing.T) {
	root := t.TempDir()
	inside := fileURI(filepath.Join(root, "a.go"))
	raw := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"result":[{"uri":"file:///etc/hosts"},{"uri":%q}]}`, inside))
	out, reply, drop := serverMessageAction(raw, root)
	if drop || reply != nil {
		t.Fatalf("unexpected drop=%v reply=%s", drop, reply)
	}
	var m struct {
		Result []map[string]any `json:"result"`
	}
	if err := json.Unmarshal(out, &m); err != nil {
		t.Fatal(err)
	}
	if len(m.Result) != 1 || m.Result[0]["uri"] != inside {
		t.Errorf("result = %v, want only the inside location", m.Result)
	}
}

func TestApplyEditIsRefused(t *testing.T) {
	reply := serverRequestReply("workspace/applyEdit", 7, nil)
	if !bytes.Contains(reply, []byte(`"applied":false`)) {
		t.Errorf("reply = %s, want applied false", reply)
	}
}

func TestFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	body := []byte(`{"jsonrpc":"2.0","id":1,"method":"initialize"}`)
	if err := encodeFrame(&buf, body); err != nil {
		t.Fatal(err)
	}
	got, err := decodeFrame(bufio.NewReader(&buf))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, body) {
		t.Errorf("got %s, want %s", got, body)
	}
}

func TestLocalOrigin(t *testing.T) {
	cases := map[string]bool{
		"http://127.0.0.1:8765": true,
		"http://localhost:5173": true,
		"http://evil.example":   false,
		"https://127.0.0.1":     false,
		"":                      false,
	}
	for origin, want := range cases {
		if got := localOrigin(origin); got != want {
			t.Errorf("localOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}

// TestLSPSession runs the real process manager against the fake server: the
// initialize root is pinned, outside results are filtered, applyEdit is refused,
// and a crash is detected and the server restarts after the backoff.
func TestLSPSession(t *testing.T) {
	root := t.TempDir()
	setRepo(root, false, "")
	defer setRepo("", false, "")
	defer lspStopAll()

	lspLookPath = func(string) (string, error) { return os.Args[0], nil }
	defer func() { lspLookPath = exec.LookPath }()
	t.Setenv("CV_FAKE_LSP", "1")

	p, err := lspAttach("go", "")
	if err != nil {
		t.Fatal(err)
	}

	send := func(raw []byte) {
		t.Helper()
		out, reply, err := prepareClientMessage(raw, root, root)
		if err != nil || reply != nil {
			t.Fatalf("client message rejected: err=%v reply=%s", err, reply)
		}
		if err := p.writeFrame(out); err != nil {
			t.Fatal(err)
		}
	}
	recv := func(proc *lspProc) map[string]any {
		t.Helper()
		deadline := time.After(5 * time.Second)
		for {
			select {
			case body := <-proc.out:
				fwd, reply, drop := serverMessageAction(body, root)
				if reply != nil {
					if err := proc.writeFrame(reply); err != nil {
						t.Fatal(err)
					}
					continue
				}
				if drop {
					continue
				}
				var m map[string]any
				if err := json.Unmarshal(fwd, &m); err != nil {
					t.Fatal(err)
				}
				return m
			case <-deadline:
				t.Fatal("timed out waiting for a server message")
				return nil
			}
		}
	}

	send(mustJSON(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": map[string]any{"rootUri": "file:///etc"}}))
	res := recv(p)
	echo := res["result"].(map[string]any)["echoRoot"]
	if echo != fileURI(root) {
		t.Fatalf("server saw rootUri %v, want the repository %s", echo, fileURI(root))
	}

	send(mustJSON(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "textDocument/definition",
		"params": map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(root, "a.go"))}}}))
	res = recv(p)
	if n := len(res["result"].([]any)); n != 1 {
		t.Fatalf("definition returned %d locations, want 1 (the outside one must be dropped)", n)
	}

	send(mustJSON(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "textDocument/hover",
		"params": map[string]any{"textDocument": map[string]any{"uri": fileURI(filepath.Join(root, "a.go"))}}}))
	recv(p) // the hover response; the applyEdit request is answered inside recv
	gotEdit := recv(p)
	if gotEdit["method"] != "fake/gotEdit" {
		t.Fatalf("expected the fake server's report, got %v", gotEdit)
	}
	if applied := gotEdit["params"].(map[string]any)["applied"]; applied != false {
		t.Errorf("applyEdit applied = %v, want false", applied)
	}

	if err := p.writeFrame([]byte(`{"jsonrpc":"2.0","method":"crash"}`)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-p.exited:
	case <-time.After(5 * time.Second):
		t.Fatal("server did not exit after crash request")
	}
	lspDetach(p)

	// The first crash waits lspBackoff[0] (1s) before the server starts again.
	p2, err := lspAttach("go", "")
	if err != nil {
		t.Fatalf("restart after crash failed: %v", err)
	}
	lspDetach(p2)
}

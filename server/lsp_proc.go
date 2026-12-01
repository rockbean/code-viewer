// Language server processes: start, framing (Content-Length), one owner at a time,
// idle reaping, and restart backoff after crashes. A server is keyed by language and
// workspace root (see lsp_root.go).
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const lspMaxProcs = 4
const lspIdle = 10 * time.Minute
const lspMaxFrame = 32 << 20
const lspCrashLimit = 3
const lspCrashReset = 30 * time.Second
const lspCrashWait = 60 * time.Second
const lspKillAfter = 2 * time.Second

// lspBackoff is the wait before a restart after the 1st and 2nd crash.
var lspBackoff = []time.Duration{time.Second, 2 * time.Second, 4 * time.Second}

// lspLookPath finds a server executable on PATH. Tests replace it.
var lspLookPath = exec.LookPath

var lspMu sync.Mutex

// The maps below are keyed by lspKey: one server per language and workspace root.
var lspProcs = map[string]*lspProc{}
var lspCrashes = map[string]int{}
var lspLastCrash = map[string]time.Time{}

// lspKey names one server: a language and the workspace root it runs in.
func lspKey(lang, root string) string {
	return lang + "\x00" + root
}

// tailBuf keeps the last few kilobytes written to it, for error messages.
type tailBuf struct {
	mu  sync.Mutex
	max int
	buf []byte
}

func (t *tailBuf) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	if over := len(t.buf) - t.max; over > 0 {
		t.buf = t.buf[over:]
	}
	return len(p), nil
}

func (t *tailBuf) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(string(t.buf))
}

// lspProc is one running language server. At most one browser session owns it.
type lspProc struct {
	key      string
	lang     string
	absRoot  string // the workspace root as an absolute folder
	cmd      *exec.Cmd
	stdin    io.WriteCloser
	wmu      sync.Mutex
	out      chan []byte
	exited   chan struct{}
	stopping atomic.Bool
	stderr   *tailBuf
	started  time.Time

	// Guarded by lspMu.
	attached bool
	lastUsed time.Time
}

// encodeFrame writes one LSP message with its Content-Length header.
func encodeFrame(w io.Writer, body []byte) error {
	if _, err := fmt.Fprintf(w, "Content-Length: %d\r\n\r\n", len(body)); err != nil {
		return err
	}
	_, err := w.Write(body)
	return err
}

// decodeFrame reads one LSP message. Headers other than Content-Length are ignored.
func decodeFrame(r *bufio.Reader) ([]byte, error) {
	length := -1
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		name, value, ok := strings.Cut(line, ":")
		if ok && strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(value))
			if err != nil || n < 0 || n > lspMaxFrame {
				return nil, errors.New("LSP 消息长度无效")
			}
			length = n
		}
	}
	if length < 0 {
		return nil, errors.New("LSP 消息缺少 Content-Length")
	}
	body := make([]byte, length)
	if _, err := io.ReadFull(r, body); err != nil {
		return nil, err
	}
	return body, nil
}

// writeFrame sends one message to the server's stdin. Writes are serialized.
func (p *lspProc) writeFrame(body []byte) error {
	p.wmu.Lock()
	defer p.wmu.Unlock()
	return encodeFrame(p.stdin, body)
}

func (p *lspProc) hasExited() bool {
	select {
	case <-p.exited:
		return true
	default:
		return false
	}
}

// readLoop forwards server messages to p.out until the pipe closes.
func (p *lspProc) readLoop(r *bufio.Reader) {
	for {
		body, err := decodeFrame(r)
		if err != nil {
			return
		}
		select {
		case p.out <- body:
		case <-p.exited:
			return
		}
	}
}

// waitLoop records the exit. An exit that was not requested counts as a crash.
func (p *lspProc) waitLoop() {
	_ = p.cmd.Wait()
	close(p.exited)
	if !p.stopping.Load() {
		lspNoteCrash(p)
	}
}

// stop asks the server to shut down, then kills it if it has not exited in time.
func (p *lspProc) stop() {
	if !p.stopping.CompareAndSwap(false, true) {
		return
	}
	_ = p.writeFrame([]byte(`{"jsonrpc":"2.0","id":"cv-shutdown","method":"shutdown"}`))
	_ = p.writeFrame([]byte(`{"jsonrpc":"2.0","method":"exit"}`))
	select {
	case <-p.exited:
	case <-time.After(lspKillAfter):
		_ = p.cmd.Process.Kill()
	}
}

// startLSP launches the whitelisted server for lang inside absRoot.
func startLSP(lang, key, absRoot string) (*lspProc, error) {
	spec, ok := lspWhitelist[lang]
	if !ok {
		return nil, &lspError{code: "unknown", message: "不支持的语言：" + lang}
	}
	exe, err := lspLookPath(spec.name)
	if err != nil {
		return nil, &lspError{code: "missing", message: spec.name + " 未安装", hint: spec.hint}
	}
	cmd := exec.Command(exe, spec.args...)
	cmd.Dir = absRoot
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	p := &lspProc{
		key:     key,
		lang:    lang,
		absRoot: absRoot,
		cmd:     cmd,
		stdin:   stdin,
		out:     make(chan []byte, 256),
		exited:  make(chan struct{}),
		stderr:  &tailBuf{max: 4096},
		started: time.Now(),
	}
	cmd.Stderr = p.stderr
	if err := cmd.Start(); err != nil {
		return nil, &lspError{code: "start", message: spec.name + " 启动失败", hint: err.Error()}
	}
	go p.readLoop(bufio.NewReader(stdout))
	go p.waitLoop()
	return p, nil
}

// lspNoteCrash counts a crash. A server that ran for a while before dying starts the count over.
func lspNoteCrash(p *lspProc) {
	lspMu.Lock()
	defer lspMu.Unlock()
	if time.Since(p.started) > lspCrashReset {
		lspCrashes[p.key] = 0
	}
	lspCrashes[p.key]++
	lspLastCrash[p.key] = time.Now()
}

// lspWaitAfterCrash applies the restart backoff. It returns an error once the
// server has crashed lspCrashLimit times in a row and the wait has not passed yet.
func lspWaitAfterCrash(key string) error {
	lspMu.Lock()
	n := lspCrashes[key]
	last := lspLastCrash[key]
	lspMu.Unlock()
	if n == 0 {
		return nil
	}
	if time.Since(last) > lspCrashWait {
		lspMu.Lock()
		lspCrashes[key] = 0
		lspMu.Unlock()
		return nil
	}
	if n >= lspCrashLimit {
		return &lspError{code: "crashed", message: "语言服务器反复崩溃，已暂停", hint: "约一分钟后再试；若持续出现，请检查该语言服务器的安装与运行环境"}
	}
	time.Sleep(lspBackoff[n-1])
	return nil
}

// lspAttach gives one session exclusive use of the server for lang in workspace root.
// A server left over from an earlier session is restarted, because the LSP initialize
// handshake can only happen once per process.
func lspAttach(lang, root string) (*lspProc, error) {
	key := lspKey(lang, root)
	abs := filepath.Join(currentRepo(), filepath.FromSlash(root))
	if err := lspWaitAfterCrash(key); err != nil {
		return nil, err
	}
	lspMu.Lock()
	defer lspMu.Unlock()
	if p := lspProcs[key]; p != nil {
		if p.attached && !p.hasExited() {
			return nil, &lspError{code: "busy", message: "该语言服务在这个工作区已被其他编辑页占用", hint: "关闭其他编辑页后重试"}
		}
		delete(lspProcs, key)
		go p.stop()
	}
	if len(lspProcs) >= lspMaxProcs && !evictIdleLocked() {
		return nil, &lspError{code: "limit", message: "语言服务器数量已达上限", hint: "关闭不用的语言的编辑页后重试"}
	}
	p, err := startLSP(lang, key, abs)
	if err != nil {
		return nil, err
	}
	p.attached = true
	p.lastUsed = time.Now()
	lspProcs[key] = p
	return p, nil
}

// evictIdleLocked stops the least recently used server that nobody is attached to.
// It reports whether one was stopped. The caller must hold lspMu.
func evictIdleLocked() bool {
	var victim string
	var oldest time.Time
	for key, p := range lspProcs {
		if p.attached && !p.hasExited() {
			continue
		}
		if victim == "" || p.lastUsed.Before(oldest) {
			victim = key
			oldest = p.lastUsed
		}
	}
	if victim == "" {
		return false
	}
	p := lspProcs[victim]
	delete(lspProcs, victim)
	go p.stop()
	return true
}

// lspDetach releases a session's hold on its server. The server stays up until it has been idle for lspIdle.
func lspDetach(p *lspProc) {
	lspMu.Lock()
	defer lspMu.Unlock()
	p.attached = false
	p.lastUsed = time.Now()
}

// lspReap stops servers that have been idle for lspIdle. It runs for the life of the process.
func lspReap() {
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for range t.C {
		lspMu.Lock()
		for key, p := range lspProcs {
			if p.attached || time.Since(p.lastUsed) < lspIdle {
				continue
			}
			delete(lspProcs, key)
			go p.stop()
		}
		lspMu.Unlock()
	}
}

// lspStopAll stops every server, for example when the repository changes.
func lspStopAll() {
	lspMu.Lock()
	defer lspMu.Unlock()
	for key, p := range lspProcs {
		delete(lspProcs, key)
		go p.stop()
	}
	lspCrashes = map[string]int{}
	lspLastCrash = map[string]time.Time{}
}

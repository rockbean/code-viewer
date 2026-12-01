// code-viewer: a lightweight local web UI for browsing, editing and
// diffing a git repository. Standard library only; shells out to git.
// Intended for local, single-user use: it binds to 127.0.0.1.
package main

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
)

//go:embed all:webdist
var webFS embed.FS

const (
	maxFileBytes = 2 << 20
	maxBodyBytes = 10 << 20
	// The empty tree object; used as the base when the repo has no commits yet.
	emptyTree = "4b825dc642cb6eb9a060e54bf8d69288fbee4904"
)

var (
	repoMu    sync.RWMutex
	repoRoot  string
	repoIsGit bool
	repoWarn  string
	debugMode bool
	refRe     = regexp.MustCompile(`^[A-Za-z0-9._/~^-]{1,200}$`)
)

var (
	errNotGit     = errors.New("此目录不是 git 仓库")
	errGitMissing = errors.New("未检测到 git 程序，请先安装 git（macOS 可执行 xcode-select --install）")
)

func currentRepo() string {
	repoMu.RLock()
	defer repoMu.RUnlock()
	return repoRoot
}

func setRepo(root string, isGit bool, warning string) {
	repoMu.Lock()
	defer repoMu.Unlock()
	repoRoot = root
	repoIsGit = isGit
	repoWarn = warning
	lspStopAll()
}

func currentWarn() string {
	repoMu.RLock()
	defer repoMu.RUnlock()
	return repoWarn
}

func inGitRepo() bool {
	repoMu.RLock()
	defer repoMu.RUnlock()
	return repoIsGit
}

func main() {
	repo := flag.String("repo", ".", "path to the git repository")
	addr := flag.String("addr", "127.0.0.1:8765", "listen address (keep it on localhost)")
	debug := flag.Bool("debug", false, "log every API request and git command")
	token := flag.String("token", os.Getenv("CV_TOKEN"), "access token; required when -addr is not a loopback address (prefer CV_TOKEN, so it stays out of the process list)")
	flag.Parse()
	debugMode = *debug
	if err := setupAuth(*addr, *token); err != nil {
		log.Fatal(err)
	}

	abs, err := filepath.Abs(expandHome(*repo))
	if err != nil {
		log.Fatal(err)
	}
	root, isGit, warn, err := detectRepo(abs)
	if err != nil {
		log.Fatal(err)
	}
	if warn != "" {
		log.Printf("warning: %s", warn)
	}
	setRepo(root, isGit, warn)

	sub, err := fs.Sub(webFS, "webdist")
	go lspReap()
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/repo", handleRepo)
	mux.HandleFunc("/api/tree", handleTree)
	mux.HandleFunc("/api/file", handleFile)
	mux.HandleFunc("/api/fs", handleFS)
	mux.HandleFunc("/api/files", handleFiles)
	mux.HandleFunc("/api/search", handleSearch)
	mux.HandleFunc("/api/lsp", handleLSP)
	mux.HandleFunc("/api/lsp/status", handleLSPStatus)
	mux.HandleFunc("/api/show", gitOnly(handleShow))
	mux.HandleFunc("/api/revs", gitOnly(handleRevs))
	mux.HandleFunc("/api/status", gitOnly(handleStatus))
	mux.HandleFunc("/api/log", gitOnly(handleLog))
	mux.HandleFunc("/api/commit-detail", gitOnly(handleCommitDetail))
	mux.HandleFunc("/api/diff", gitOnly(handleDiff))
	mux.HandleFunc("/api/stage", gitOnly(handleStage))
	mux.HandleFunc("/api/commit", gitOnly(handleCommit))
	mux.Handle("/", http.FileServer(http.FS(sub)))

	log.Printf("code-viewer: repo=%s  open http://%s", root, *addr)
	if authToken != "" {
		log.Printf("access token enabled; open http://%s/?token=<your token>", *addr)
	}
	log.Fatal(http.ListenAndServe(*addr, guard(logRequests(mux))))
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if debugMode {
			log.Printf("%s %s", r.Method, redactToken(r.URL))
		}
		next.ServeHTTP(w, r)
	})
}

// redactToken returns the request target with the token parameter replaced, so a
// debug log never holds a credential.
func redactToken(u *url.URL) string {
	if !u.Query().Has("token") {
		return u.RequestURI()
	}
	c := *u
	q := c.Query()
	q.Set("token", "REDACTED")
	c.RawQuery = q.Encode()
	return c.RequestURI()
}

// ---- helpers -------------------------------------------------------------

// findGitMarker walks up from dir looking for a ".git" entry (a directory in a
// normal repository, a file in a worktree or submodule). It returns the folder that
// holds it, or "" when dir is not inside any repository. It only inspects the
// filesystem, so the result does not depend on git's messages or the system language.
func findGitMarker(dir string) string {
	for d := dir; ; {
		if _, err := os.Lstat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return ""
		}
		d = parent
	}
}

// detectRepo resolves dir to the folder the UI browses. It returns the root, whether
// git features are available, and an optional warning. The decision comes from the
// filesystem (a ".git" entry above dir). git only confirms the top level: exit status 0
// means success. If a ".git" exists but git cannot read it, dir is browsed as a plain
// folder and the warning carries git's message. Only a missing git program is an error.
func detectRepo(dir string) (string, bool, string, error) {
	info, err := os.Stat(dir)
	if err != nil {
		return "", false, "", err
	}
	if !info.IsDir() {
		return "", false, "", fmt.Errorf("%s 不是目录", dir)
	}
	if findGitMarker(dir) == "" {
		return dir, false, "", nil
	}
	if _, err := exec.LookPath("git"); err != nil {
		return "", false, "", errGitMissing
	}
	cmd := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		warning := "检测到 .git 但无法识别为仓库，已按普通文件夹打开，Git 功能已关闭：" + msg
		return dir, false, warning, nil
	}
	return strings.TrimSpace(stdout.String()), true, "", nil
}

// gitOnly rejects git endpoints while the open folder is not a git repository.
func gitOnly(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !inGitRepo() {
			fail(w, http.StatusConflict, errNotGit)
			return
		}
		h(w, r)
	}
}

func runGit(args ...string) (string, error) {
	if !inGitRepo() {
		return "", errNotGit
	}
	if debugMode {
		log.Printf("git %s", strings.Join(args, " "))
	}
	full := append([]string{"-C", currentRepo(), "-c", "core.quotepath=off"}, args...)
	cmd := exec.Command("git", full...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("%s", msg)
	}
	return stdout.String(), nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		fail(w, http.StatusMethodNotAllowed, fmt.Errorf("method %s not allowed", r.Method))
		return false
	}
	return true
}

func expandHome(p string) string {
	if p == "~" || strings.HasPrefix(p, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(p, "~"))
		}
	}
	return p
}

// resolve turns a client path into a clean repo-relative path and an absolute
// path. Clean drops leading "../" segments. Anything under .git is refused.
func resolve(rel string) (string, string, error) {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+rel)), "/")
	for _, part := range strings.Split(clean, "/") {
		if part == ".git" {
			return "", "", fmt.Errorf("access to .git is not allowed")
		}
	}
	return clean, filepath.Join(currentRepo(), filepath.FromSlash(clean)), nil
}

func joinRel(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

func hasCommits() bool {
	_, err := runGit("rev-parse", "--verify", "-q", "HEAD")
	return err == nil
}

func inHEAD(rel string) bool {
	_, err := runGit("cat-file", "-e", "HEAD:"+rel)
	return err == nil
}

// ---- repo -----------------------------------------------------------------

func repoInfo() map[string]any {
	info := map[string]any{
		"root":       currentRepo(),
		"isGit":      inGitRepo(),
		"warning":    currentWarn(),
		"branch":     "",
		"hasCommits": false,
	}
	if inGitRepo() {
		branch, _ := runGit("rev-parse", "--abbrev-ref", "HEAD")
		info["branch"] = strings.TrimSpace(branch)
		info["hasCommits"] = hasCommits()
	}
	return info
}

type repoRequest struct {
	Path string `json:"path"`
}

// handleRepo: GET returns the current repo; POST switches to another local repo.
func handleRepo(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, repoInfo())
	case http.MethodPost:
		var req repoRequest
		r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		abs, err := filepath.Abs(expandHome(strings.TrimSpace(req.Path)))
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		root, isGit, warn, err := detectRepo(abs)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		setRepo(root, isGit, warn)
		writeJSON(w, http.StatusOK, repoInfo())
	default:
		fail(w, http.StatusMethodNotAllowed, fmt.Errorf("method %s not allowed", r.Method))
	}
}

// ---- file tree and file content -------------------------------------------

type treeEntry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

func handleTree(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	rel, full, err := resolve(r.URL.Query().Get("path"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	dirEntries, err := os.ReadDir(full)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	entries := make([]treeEntry, 0, len(dirEntries))
	for _, de := range dirEntries {
		if de.Name() == ".git" {
			continue
		}
		entries = append(entries, treeEntry{Name: de.Name(), Path: joinRel(rel, de.Name()), IsDir: de.IsDir()})
	}
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].IsDir != entries[j].IsDir {
			return entries[i].IsDir
		}
		return strings.ToLower(entries[i].Name) < strings.ToLower(entries[j].Name)
	})
	writeJSON(w, http.StatusOK, entries)
}

func handleFile(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		readFile(w, r)
	case http.MethodPut:
		saveFile(w, r)
	default:
		fail(w, http.StatusMethodNotAllowed, fmt.Errorf("method %s not allowed", r.Method))
	}
}

func readFile(w http.ResponseWriter, r *http.Request) {
	rel, full, err := resolve(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
		return
	}
	info, err := os.Stat(full)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if info.IsDir() {
		fail(w, http.StatusBadRequest, fmt.Errorf("%s is a directory", rel))
		return
	}
	if info.Size() > maxFileBytes {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Errorf("file is larger than 2 MB"))
		return
	}
	data, err := os.ReadFile(full)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if bytes.IndexByte(data, 0) >= 0 {
		fail(w, http.StatusUnsupportedMediaType, fmt.Errorf("binary file, not shown"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": rel, "content": string(data), "size": info.Size()})
}

type saveRequest struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// saveFile only overwrites existing regular files; creation goes through /api/fs.
func saveFile(w http.ResponseWriter, r *http.Request) {
	var req saveRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rel, full, err := resolve(req.Path)
	if err != nil || rel == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
		return
	}
	info, err := os.Stat(full)
	if err != nil {
		fail(w, http.StatusNotFound, err)
		return
	}
	if !info.Mode().IsRegular() {
		fail(w, http.StatusBadRequest, fmt.Errorf("%s is not a regular file", rel))
		return
	}
	if err := os.WriteFile(full, []byte(req.Content), info.Mode().Perm()); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": rel, "status": "saved"})
}

// ---- file system operations (create, rename, trash, revert) ----------------

type fsRequest struct {
	Action  string `json:"action"` // create_file | create_dir | rename | trash | revert
	Path    string `json:"path"`
	NewPath string `json:"newPath"`
}

func handleFS(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req fsRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	rel, full, err := resolve(req.Path)
	if err != nil || rel == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
		return
	}
	switch req.Action {
	case "create_file":
		err = createFile(full)
	case "create_dir":
		err = os.Mkdir(full, 0o755)
	case "rename":
		newRel, newFull, rerr := resolve(req.NewPath)
		if rerr != nil || newRel == "" {
			err = fmt.Errorf("invalid new path")
		} else {
			err = renamePath(full, newFull)
		}
	case "trash":
		_, err = trashPath(full)
	case "revert":
		if !inGitRepo() {
			fail(w, http.StatusConflict, errNotGit)
			return
		}
		err = revertPath(rel, full)
	default:
		fail(w, http.StatusBadRequest, fmt.Errorf("unknown action %q", req.Action))
		return
	}
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func createFile(full string) error {
	if _, err := os.Lstat(full); err == nil {
		return fmt.Errorf("already exists")
	}
	return os.WriteFile(full, nil, 0o644)
}

func renamePath(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return fmt.Errorf("target already exists")
	}
	return os.Rename(from, to)
}

// trashPath moves an item to ~/.Trash (recoverable), Finder-style naming on conflicts.
func trashPath(full string) (string, error) {
	if _, err := os.Lstat(full); err != nil {
		return "", err
	}
	dir, err := trashDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	base := filepath.Base(full)
	dest := filepath.Join(dir, base)
	for i := 2; ; i++ {
		_, statErr := os.Lstat(dest)
		if os.IsNotExist(statErr) {
			break
		}
		if statErr != nil {
			return "", statErr
		}
		dest = filepath.Join(dir, fmt.Sprintf("%s %d", base, i))
	}
	if err := movePath(full, dest); err != nil {
		return "", fmt.Errorf("move to trash failed: %w", err)
	}
	return dest, nil
}

// trashDir is ~/.Trash unless CV_TRASH_DIR is set (the Docker image sets it).
func trashDir() (string, error) {
	if d := os.Getenv("CV_TRASH_DIR"); d != "" {
		return d, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".Trash"), nil
}

// movePath renames src to dst. When they are on different filesystems (for
// example a bind mount in Docker), it copies the tree and then removes src.
func movePath(src, dst string) error {
	err := os.Rename(src, dst)
	if err == nil {
		return nil
	}
	var le *os.LinkError
	if !errors.As(err, &le) || !errors.Is(le.Err, syscall.EXDEV) {
		return err
	}
	if err := copyTree(src, dst); err != nil {
		_ = os.RemoveAll(dst)
		return err
	}
	return os.RemoveAll(src)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case info.IsDir():
			return os.MkdirAll(target, info.Mode().Perm()|0o700)
		case info.Mode()&os.ModeSymlink != 0:
			link, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(link, target)
		case info.Mode().IsRegular():
			return copyFile(p, target, info.Mode().Perm())
		default:
			return fmt.Errorf("cannot move special file %s", p)
		}
	})
}

func copyFile(src, dst string, perm os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// revertPath restores a tracked path to HEAD (index and worktree). A path that
// is not in HEAD is unstaged and moved to the trash instead.
func revertPath(rel, full string) error {
	if !hasCommits() || !inHEAD(rel) {
		if _, err := runGit("rm", "-r", "--cached", "-q", "--ignore-unmatch", "--", rel); err != nil {
			return err
		}
		_, err := trashPath(full)
		return err
	}
	_, err := runGit("restore", "--source=HEAD", "--staged", "--worktree", "--", rel)
	return err
}

// ---- versions: file content and existence at a revision --------------------

// handleShow returns a file's content at a revision (HEAD or a commit hash).
// exists=false when the path is not a file at that revision.
func handleShow(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	q := r.URL.Query()
	rev := q.Get("rev")
	if !refRe.MatchString(rev) {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid revision"))
		return
	}
	rel, _, err := resolve(q.Get("path"))
	if err != nil || rel == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
		return
	}
	spec := rev + ":" + rel
	kind, err := runGit("cat-file", "-t", spec)
	if err != nil || strings.TrimSpace(kind) != "blob" {
		writeJSON(w, http.StatusOK, map[string]any{"exists": false, "path": rel, "rev": rev})
		return
	}
	data, err := runGit("cat-file", "-p", spec)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	if len(data) > maxFileBytes {
		fail(w, http.StatusRequestEntityTooLarge, fmt.Errorf("file is larger than 2 MB"))
		return
	}
	if strings.IndexByte(data, 0) >= 0 {
		fail(w, http.StatusUnsupportedMediaType, fmt.Errorf("binary file, not shown"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"exists": true, "path": rel, "rev": rev, "content": data})
}

// handleRevs reports, for HEAD and the most recent 100 commits, whether the
// given path exists at that revision. The frontend greys out the others.
func handleRevs(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	rel, _, err := resolve(r.URL.Query().Get("path"))
	if err != nil || rel == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
		return
	}
	result := map[string]bool{"HEAD": false}
	if hasCommits() {
		result["HEAD"] = inHEAD(rel)
		out, err := runGit("rev-list", "-n", "100", "HEAD")
		if err != nil {
			fail(w, http.StatusInternalServerError, err)
			return
		}
		for _, h := range strings.Fields(out) {
			_, cerr := runGit("cat-file", "-e", h+":"+rel)
			result[h] = cerr == nil
		}
	}
	writeJSON(w, http.StatusOK, result)
}

// ---- git: status, log, commit detail ----------------------------------------

type change struct {
	Path     string `json:"path"`
	Index    string `json:"index"`    // staged state letter; " " when nothing is staged
	Worktree string `json:"worktree"` // unstaged state letter; "?" for untracked
}

func handleStatus(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	out, err := runGit("status", "--porcelain=v1", "-z", "--untracked-files=all")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	changes := []change{}
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		p := parts[i]
		if len(p) < 4 {
			continue
		}
		x, y := p[0:1], p[1:2]
		if x == "R" || x == "C" {
			i++ // with -z, the original path of a rename/copy follows as its own token
		}
		changes = append(changes, change{Path: p[3:], Index: x, Worktree: y})
	}
	writeJSON(w, http.StatusOK, map[string]any{"branch": repoInfo()["branch"], "changes": changes})
}

type commit struct {
	Hash    string `json:"hash"`
	Short   string `json:"short"`
	Author  string `json:"author"`
	Date    string `json:"date"`
	Subject string `json:"subject"`
}

func handleLog(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	commits := []commit{}
	if !hasCommits() {
		writeJSON(w, http.StatusOK, commits)
		return
	}
	n := 100
	if v, err := strconv.Atoi(r.URL.Query().Get("n")); err == nil && v > 0 && v <= 500 {
		n = v
	}
	args := []string{"log", "-n", strconv.Itoa(n), "--date=short", "--format=%H%x1f%h%x1f%an%x1f%ad%x1f%s"}
	if p := r.URL.Query().Get("path"); p != "" {
		rel, _, rerr := resolve(p)
		if rerr != nil || rel == "" {
			fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
			return
		}
		args = append(args, "--follow", "--", rel)
	}
	out, err := runGit(args...)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
		f := strings.Split(line, "\x1f")
		if len(f) < 5 {
			continue
		}
		commits = append(commits, commit{Hash: f[0], Short: f[1], Author: f[2], Date: f[3], Subject: f[4]})
	}
	writeJSON(w, http.StatusOK, commits)
}

type commitFile struct {
	Status  string `json:"status"` // A, M, D, R, C, T
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
}

type commitDetail struct {
	Hash    string       `json:"hash"`
	Short   string       `json:"short"`
	Author  string       `json:"author"`
	Date    string       `json:"date"`
	Subject string       `json:"subject"`
	Body    string       `json:"body"`
	Files   []commitFile `json:"files"`
	Diff    string       `json:"diff"`
}

func handleCommitDetail(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	hash := r.URL.Query().Get("hash")
	if !refRe.MatchString(hash) {
		fail(w, http.StatusBadRequest, fmt.Errorf("invalid revision"))
		return
	}
	relPath := ""
	if p := r.URL.Query().Get("path"); p != "" {
		rel, _, rerr := resolve(p)
		if rerr != nil || rel == "" {
			fail(w, http.StatusBadRequest, fmt.Errorf("invalid path"))
			return
		}
		relPath = rel
	}
	meta, err := runGit("show", "-s", "--date=short", "--format=%H%x1f%h%x1f%an%x1f%ad%x1f%s%x1f%b", hash)
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	parts := strings.SplitN(strings.TrimRight(meta, "\n"), "\x1f", 6)
	if len(parts) < 5 {
		fail(w, http.StatusInternalServerError, fmt.Errorf("unexpected commit metadata"))
		return
	}
	body := ""
	if len(parts) == 6 {
		body = strings.TrimSpace(parts[5])
	}
	nsArgs := []string{"show", "--format=", "--name-status", "-M", hash}
	if relPath != "" {
		nsArgs = append(nsArgs, "--", relPath)
	}
	nameStatus, err := runGit(nsArgs...)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	files := []commitFile{}
	for _, line := range strings.Split(strings.TrimSpace(nameStatus), "\n") {
		f := strings.Split(line, "\t")
		if len(f) < 2 || f[0] == "" {
			continue
		}
		cf := commitFile{Status: f[0][:1], Path: f[len(f)-1]}
		if len(f) == 3 {
			cf.OldPath = f[1]
		}
		files = append(files, cf)
	}
	dArgs := []string{"show", "--no-color", "--no-ext-diff", "--format=", "-M", hash}
	if relPath != "" {
		dArgs = append(dArgs, "--", relPath)
	}
	diff, err := runGit(dArgs...)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, commitDetail{
		Hash: parts[0], Short: parts[1], Author: parts[2], Date: parts[3],
		Subject: parts[4], Body: body, Files: files, Diff: diff,
	})
}

// handleDiff supports:
//
//	mode=worktree              working tree (staged + unstaged) vs HEAD
//	mode=revworktree&from=REV  working tree vs a given revision
//	mode=commits&from&to       commit A vs commit B
//	mode=commit&from=HASH      what one commit changed (vs its parent)
//
// with an optional path=... to restrict the diff to one file.
func handleDiff(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	q := r.URL.Query()
	base := []string{"--no-color", "--no-ext-diff"}
	var args []string
	switch q.Get("mode") {
	case "worktree":
		from := "HEAD"
		if !hasCommits() {
			from = emptyTree
		}
		args = append(append([]string{"diff"}, base...), from)
	case "revworktree":
		rev := q.Get("from")
		if !refRe.MatchString(rev) {
			fail(w, http.StatusBadRequest, fmt.Errorf("invalid revision"))
			return
		}
		args = append(append([]string{"diff"}, base...), rev)
	case "commits":
		from, to := q.Get("from"), q.Get("to")
		if !refRe.MatchString(from) || !refRe.MatchString(to) {
			fail(w, http.StatusBadRequest, fmt.Errorf("invalid revision"))
			return
		}
		args = append(append([]string{"diff"}, base...), from, to)
	case "commit":
		rev := q.Get("from")
		if !refRe.MatchString(rev) {
			fail(w, http.StatusBadRequest, fmt.Errorf("invalid revision"))
			return
		}
		args = append(append([]string{"show", "--format="}, base...), rev)
	default:
		fail(w, http.StatusBadRequest, fmt.Errorf("unknown diff mode"))
		return
	}
	if p := q.Get("path"); p != "" {
		rel, _, err := resolve(p)
		if err != nil {
			fail(w, http.StatusBadRequest, err)
			return
		}
		args = append(args, "--", rel)
	}
	out, err := runGit(args...)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"diff": out})
}

// ---- git: stage / unstage / commit ----------------------------------------

type stageRequest struct {
	Action string   `json:"action"` // "stage" or "unstage"
	Paths  []string `json:"paths"`
}

func handleStage(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req stageRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	if len(req.Paths) == 0 {
		fail(w, http.StatusBadRequest, fmt.Errorf("no paths given"))
		return
	}
	rels := make([]string, 0, len(req.Paths))
	for _, p := range req.Paths {
		rel, _, err := resolve(p)
		if err != nil || rel == "" {
			fail(w, http.StatusBadRequest, fmt.Errorf("invalid path %q", p))
			return
		}
		rels = append(rels, rel)
	}
	var args []string
	switch req.Action {
	case "stage":
		args = append([]string{"add", "-A", "--"}, rels...)
	case "unstage":
		if hasCommits() {
			args = append([]string{"reset", "-q", "HEAD", "--"}, rels...)
		} else {
			args = append([]string{"rm", "-r", "--cached", "-q", "--"}, rels...)
		}
	default:
		fail(w, http.StatusBadRequest, fmt.Errorf("action must be stage or unstage"))
		return
	}
	if _, err := runGit(args...); err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

type commitRequest struct {
	Message string `json:"message"`
}

func handleCommit(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req commitRequest
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	msg := strings.TrimSpace(req.Message)
	if msg == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("commit message is empty"))
		return
	}
	out, err := runGit("commit", "-m", msg)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"output": out})
}

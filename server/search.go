// Content search (/api/search) and file listing (/api/files).
// Standard library only. Git folders list files with git's own ignore rules; plain
// folders use a fixed exclusion list. Symlinks are never followed.
package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	searchMaxQuery     = 200
	searchMaxResults   = 500
	searchMaxPerFile   = 100
	searchContextRunes = 40 // runes kept on each side of a match
	searchMatchRunes   = 200
	searchTimeout      = 10 * time.Second
	searchMaxFileBytes = 2 << 20
	searchMaxLineBytes = 1 << 20
	searchBinaryProbe  = 8 << 10
	fileListMax        = 50000
)

// Names skipped in plain (non-git) folders. Git folders follow .gitignore instead.
var plainExcluded = map[string]bool{".git": true, "node_modules": true, ".DS_Store": true}

var wsRun = regexp.MustCompile(`\s+`)

type listEntry struct {
	Path  string `json:"path"`
	IsDir bool   `json:"isDir"`
}

type searchHit struct {
	Path   string `json:"path"`
	Line   int    `json:"line"`
	Col    int    `json:"col"`    // 1-based, in characters
	Before string `json:"before"` // up to 40 characters before the match, "…" when cut
	Match  string `json:"match"`
	After  string `json:"after"` // up to 40 characters after the match, "…" when cut
}

type searchResponse struct {
	Results   []searchHit `json:"results"`
	Truncated bool        `json:"truncated"`
}

// ---- patterns and path filters ----------------------------------------------

// buildPattern turns the user's query into a regexp. Literal queries are escaped.
// Word matching wraps the query in \b (ASCII word boundaries, see the design notes).
func buildPattern(q string, regex, cs, word bool) (*regexp.Regexp, error) {
	src := q
	if !regex {
		src = regexp.QuoteMeta(q)
	}
	if word {
		src = `\b(?:` + src + `)\b`
	}
	if !cs {
		src = `(?i)` + src
	}
	return regexp.Compile(src)
}

// parsePatterns splits a comma-separated list of repository-relative globs.
// Absolute paths and ".." segments are rejected.
func parsePatterns(s string) ([]string, error) {
	var out []string
	for _, p := range strings.Split(s, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.HasPrefix(p, "/") || filepath.IsAbs(p) {
			return nil, fmt.Errorf("路径过滤只能使用仓库内的相对路径：%s", p)
		}
		for _, seg := range strings.Split(p, "/") {
			if seg == ".." {
				return nil, fmt.Errorf("路径过滤不能包含 ..：%s", p)
			}
		}
		if _, err := path.Match(p, ""); err != nil {
			return nil, fmt.Errorf("路径通配无效：%s", p)
		}
		out = append(out, p)
	}
	return out, nil
}

type pathFilter struct {
	include, exclude []string
}

func (f pathFilter) allow(rel string) bool {
	if len(f.include) > 0 && !matchAny(f.include, rel) {
		return false
	}
	return !matchAny(f.exclude, rel)
}

// matchAny: a pattern without "/" matches the file name; otherwise the relative path.
func matchAny(pats []string, rel string) bool {
	for _, p := range pats {
		target := rel
		if !strings.Contains(p, "/") {
			target = path.Base(rel)
		}
		if ok, _ := path.Match(p, target); ok {
			return true
		}
	}
	return false
}

// ---- file listing ----------------------------------------------------------------

// listFiles returns repository-relative paths of regular files, plus the folders
// that contain them when dirs is true. The bool reports that the list was capped.
func listFiles(ctx context.Context, root string, dirs bool) ([]listEntry, bool, error) {
	if inGitRepo() {
		return listGit(root, dirs)
	}
	return walkPlain(ctx, root, dirs)
}

// listGit uses git's own view: tracked files plus untracked files that are not ignored.
// Entries that are deleted, symlinks or submodules are skipped.
func listGit(root string, dirs bool) ([]listEntry, bool, error) {
	out, err := runGit("ls-files", "-z", "--cached", "--others", "--exclude-standard")
	if err != nil {
		return nil, false, err
	}
	entries := make([]listEntry, 0)
	seen := map[string]bool{}
	truncated := false
	for _, rel := range strings.Split(out, "\x00") {
		if rel == "" {
			continue
		}
		info, lerr := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		if lerr != nil || !info.Mode().IsRegular() {
			continue
		}
		if len(entries) >= fileListMax {
			truncated = true
			break
		}
		entries = append(entries, listEntry{Path: rel})
		if !dirs {
			continue
		}
		for d := path.Dir(rel); d != "." && d != "/" && !seen[d]; d = path.Dir(d) {
			seen[d] = true
			entries = append(entries, listEntry{Path: d, IsDir: true})
		}
	}
	return entries, truncated, nil
}

// walkPlain lists a folder that is not a git repository, with a fixed exclusion list.
func walkPlain(ctx context.Context, root string, dirs bool) ([]listEntry, bool, error) {
	entries := make([]listEntry, 0)
	truncated := false
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			truncated = true
			return fs.SkipAll
		}
		if err != nil {
			if p == root {
				return err
			}
			return nil
		}
		if p == root {
			return nil
		}
		if plainExcluded[d.Name()] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		rel, rerr := filepath.Rel(root, p)
		if rerr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if dirs {
				entries = append(entries, listEntry{Path: rel, IsDir: true})
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil // symlinks and special files are not followed
		}
		if len(entries) >= fileListMax {
			truncated = true
			return fs.SkipAll
		}
		entries = append(entries, listEntry{Path: rel})
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	return entries, truncated, nil
}

func handleFiles(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	entries, truncated, err := listFiles(r.Context(), currentRepo(), r.URL.Query().Get("dirs") == "1")
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "truncated": truncated})
}

// ---- content search ----------------------------------------------------------------

func handleSearch(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodGet) {
		return
	}
	q := r.URL.Query()
	query := q.Get("q")
	if query == "" {
		fail(w, http.StatusBadRequest, fmt.Errorf("搜索内容不能为空"))
		return
	}
	if utf8.RuneCountInString(query) > searchMaxQuery {
		fail(w, http.StatusBadRequest, fmt.Errorf("搜索内容最长 %d 个字符", searchMaxQuery))
		return
	}
	re, err := buildPattern(query, q.Get("regex") == "1", q.Get("case") == "1", q.Get("word") == "1")
	if err != nil {
		fail(w, http.StatusBadRequest, fmt.Errorf("正则表达式无效：%v", err))
		return
	}
	inc, err := parsePatterns(q.Get("include"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	exc, err := parsePatterns(q.Get("exclude"))
	if err != nil {
		fail(w, http.StatusBadRequest, err)
		return
	}
	filter := pathFilter{include: inc, exclude: exc}

	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()

	root := currentRepo()
	entries, listTrunc, err := listFiles(ctx, root, false)
	if err != nil {
		fail(w, http.StatusInternalServerError, err)
		return
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir && filter.allow(e.Path) {
			files = append(files, e.Path)
		}
	}
	sort.Strings(files)

	hits, searchTrunc := searchFiles(ctx, root, re, files)
	writeJSON(w, http.StatusOK, searchResponse{Results: hits, Truncated: listTrunc || searchTrunc})
}

// searchFiles scans files in parallel and returns hits in file order. When the total
// reaches searchMaxResults the scan is cancelled, so the result is a subset of the
// matches, not guaranteed to be the first ones in path order.
func searchFiles(parent context.Context, root string, re *regexp.Regexp, files []string) ([]searchHit, bool) {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	type result struct {
		idx   int
		hits  []searchHit
		trunc bool
	}
	jobs := make(chan int)
	results := make(chan result)
	var wg sync.WaitGroup
	for i := 0; i < runtime.NumCPU(); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				hits, trunc := searchOne(ctx, root, re, files[idx])
				results <- result{idx: idx, hits: hits, trunc: trunc}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i := range files {
			select {
			case jobs <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	perFile := make([][]searchHit, len(files))
	total := 0
	truncated := false
	for res := range results {
		perFile[res.idx] = res.hits
		total += len(res.hits)
		truncated = truncated || res.trunc
		if total >= searchMaxResults {
			cancel()
		}
	}

	out := []searchHit{}
	for _, hs := range perFile {
		for _, h := range hs {
			if len(out) >= searchMaxResults {
				return out, true
			}
			out = append(out, h)
		}
	}
	return out, truncated || total >= searchMaxResults || parent.Err() != nil
}

// searchOne scans one file. Binary files, files over 2 MB and unreadable files are skipped.
func searchOne(ctx context.Context, root string, re *regexp.Regexp, rel string) ([]searchHit, bool) {
	f, err := os.Open(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		return nil, false
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > searchMaxFileBytes {
		return nil, false
	}
	probe := make([]byte, searchBinaryProbe)
	n, _ := f.Read(probe)
	if bytes.IndexByte(probe[:n], 0) >= 0 {
		return nil, false
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, false
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), searchMaxLineBytes)
	var hits []searchHit
	lineNo := 0
	for sc.Scan() {
		if ctx.Err() != nil {
			return hits, true
		}
		lineNo++
		line := sc.Text()
		for _, loc := range re.FindAllStringIndex(line, -1) {
			if loc[0] == loc[1] {
				continue // empty matches are not results
			}
			if len(hits) >= searchMaxPerFile {
				return hits, true
			}
			hits = append(hits, makeHit(rel, lineNo, line, loc[0], loc[1]))
		}
	}
	return hits, false
}

// makeHit builds one result row. Whitespace runs become one space, and the context
// on each side is cut to searchContextRunes characters.
func makeHit(rel string, lineNo int, line string, start, end int) searchHit {
	before := wsRun.ReplaceAllString(line[:start], " ")
	after := wsRun.ReplaceAllString(line[end:], " ")
	match := line[start:end]
	if mr := []rune(match); len(mr) > searchMatchRunes {
		match = string(mr[:searchMatchRunes]) + "…"
	}
	return searchHit{
		Path:   rel,
		Line:   lineNo,
		Col:    utf8.RuneCountInString(line[:start]) + 1,
		Before: clipBefore(before),
		Match:  match,
		After:  clipAfter(after),
	}
}

func clipBefore(s string) string {
	r := []rune(s)
	if len(r) <= searchContextRunes {
		return s
	}
	return "…" + strings.TrimLeft(string(r[len(r)-searchContextRunes:]), " ")
}

func clipAfter(s string) string {
	r := []rune(s)
	if len(r) <= searchContextRunes {
		return s
	}
	return strings.TrimRight(string(r[:searchContextRunes]), " ") + "…"
}

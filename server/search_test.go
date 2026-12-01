package main

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestBuildPatternLiteralEscapes(t *testing.T) {
	re, err := buildPattern("a.b", false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	if re.MatchString("axb") {
		t.Error("literal '.' matched any character")
	}
	if !re.MatchString("a.b") {
		t.Error("literal text was not matched")
	}
}

func TestBuildPatternCaseAndWord(t *testing.T) {
	re, err := buildPattern("foo", false, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !re.MatchString("Foo bar") {
		t.Error("case-insensitive word match failed")
	}
	if re.MatchString("foobar") {
		t.Error("word match matched inside a longer word")
	}
}

func TestBuildPatternRejectsBadRegex(t *testing.T) {
	if _, err := buildPattern("(", true, true, false); err == nil {
		t.Error("expected an error for an invalid regex")
	}
}

func TestParsePatterns(t *testing.T) {
	for _, bad := range []string{"/etc/*", "../secret", "a/../../b"} {
		if _, err := parsePatterns(bad); err == nil {
			t.Errorf("expected %q to be rejected", bad)
		}
	}
	got, err := parsePatterns(" *.go, docs/*.md ,")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Errorf("got %v, want 2 patterns", got)
	}
}

func TestMakeHitClipsContext(t *testing.T) {
	line := strings.Repeat("a", 100) + " NEEDLE " + strings.Repeat("b", 100)
	loc := regexp.MustCompile("NEEDLE").FindStringIndex(line)
	h := makeHit("x.txt", 3, line, loc[0], loc[1])
	if h.Match != "NEEDLE" {
		t.Errorf("match = %q", h.Match)
	}
	if h.Line != 3 {
		t.Errorf("line = %d", h.Line)
	}
	before := strings.TrimPrefix(h.Before, "…")
	after := strings.TrimSuffix(h.After, "…")
	if !strings.HasPrefix(h.Before, "…") || utf8.RuneCountInString(before) > searchContextRunes {
		t.Errorf("before not clipped: %q", h.Before)
	}
	if !strings.HasSuffix(h.After, "…") || utf8.RuneCountInString(after) > searchContextRunes {
		t.Errorf("after not clipped: %q", h.After)
	}
}

func TestMakeHitCollapsesWhitespace(t *testing.T) {
	line := "x\t\t\ty NEEDLE z"
	loc := regexp.MustCompile("NEEDLE").FindStringIndex(line)
	h := makeHit("x.txt", 1, line, loc[0], loc[1])
	if h.Before != "x y " {
		t.Errorf("before = %q, want %q", h.Before, "x y ")
	}
	if h.After != " z" {
		t.Errorf("after = %q, want %q", h.After, " z")
	}
}

func TestSearchPlainFolder(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"a.txt":             "hello world\nhello again\n",
		"sub/b.go":          "package x // hello\n",
		"node_modules/c.js": "hello\n",
		"bin.dat":           "hello\x00binary\n",
	}
	for rel, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setRepo(dir, false, "")
	defer setRepo("", false, "")

	ctx := context.Background()
	entries, _, err := listFiles(ctx, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	var paths []string
	for _, e := range entries {
		if !e.IsDir {
			paths = append(paths, e.Path)
		}
	}
	sort.Strings(paths)

	re, err := buildPattern("hello", false, true, false)
	if err != nil {
		t.Fatal(err)
	}
	hits, trunc := searchFiles(ctx, dir, re, paths)
	if trunc {
		t.Error("unexpected truncation")
	}
	counts := map[string]int{}
	for _, h := range hits {
		counts[h.Path]++
	}
	want := map[string]int{"a.txt": 2, "sub/b.go": 1}
	if len(counts) != len(want) {
		t.Fatalf("got %v, want %v", counts, want)
	}
	for k, v := range want {
		if counts[k] != v {
			t.Errorf("%s: got %d hits, want %d", k, counts[k], v)
		}
	}
}

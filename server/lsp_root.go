package main

import (
	"errors"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Workspace roots for language servers. A server works inside one build root: the
// nearest folder above a file that holds a build marker for the file's language,
// never above the repository. Without a marker the root is the repository itself.

// lspMarkers names, per language key, the entries that mark a build root.
// Folders whose name ends in .xcworkspace or .xcodeproj also count for swift.
var lspMarkers = map[string][]string{
	"go":         {"go.mod"},
	"swift":      {"Package.swift"},
	"c":          {"compile_commands.json"},
	"cpp":        {"compile_commands.json"},
	"objc":       {"compile_commands.json"},
	"objcpp":     {"compile_commands.json"},
	"rust":       {"Cargo.toml"},
	"java":       {"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts"},
	"typescript": {"tsconfig.json", "jsconfig.json", "package.json"},
	"javascript": {"tsconfig.json", "jsconfig.json", "package.json"},
}

// hasLSPMarker reports whether dir (an absolute folder) holds a marker for lang.
func hasLSPMarker(lang, dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	names := lspMarkers[lang]
	for _, e := range entries {
		n := e.Name()
		for _, m := range names {
			if n == m {
				return true
			}
		}
		if lang == "swift" && (strings.HasSuffix(n, ".xcworkspace") || strings.HasSuffix(n, ".xcodeproj")) {
			return true
		}
	}
	return false
}

// lspRootFor returns the workspace root of relFile for lang, as a repository-relative
// folder ("" means the repository itself). It walks up from the file's folder.
func lspRootFor(lang, relFile string) string {
	clean, _, err := resolve(relFile)
	if err != nil {
		return ""
	}
	dir := ""
	if clean != "" {
		dir = path.Dir(clean)
		if dir == "." {
			dir = ""
		}
	}
	for {
		if hasLSPMarker(lang, filepath.Join(currentRepo(), filepath.FromSlash(dir))) {
			return dir
		}
		if dir == "" {
			return ""
		}
		dir = path.Dir(dir)
		if dir == "." {
			dir = ""
		}
	}
}

// sessionRoot checks a workspace root the browser asked for. It must be a folder inside
// the repository. It returns the cleaned repository-relative path.
func sessionRoot(rel string) (string, error) {
	if strings.Contains(rel, "..") || filepath.IsAbs(rel) {
		return "", errors.New("工作区根目录必须位于仓库内")
	}
	clean, full, err := resolve(rel)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(full)
	if err != nil || !info.IsDir() {
		return "", errors.New("工作区根目录不存在")
	}
	if err := validateURI(fileURI(full), currentRepo()); err != nil {
		return "", err
	}
	return clean, nil
}

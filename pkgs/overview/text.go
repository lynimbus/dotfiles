package main

import (
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

var nixStoreRe = regexp.MustCompile(`/nix/store/[a-z0-9]{32}-([^/\s"']+)`)

// prettyPath shortens Nix store paths to their human-readable name-version
// suffix while callers keep the full path for tooltips or copy actions.
func prettyPath(text string) string {
	return nixStoreRe.ReplaceAllString(text, "$1")
}

// softWrapToken inserts zero-width space break opportunities after punctuation
// characters for visual display only. Callers must keep the clean string for
// accessible labels and clipboard data.
func softWrapToken(text string) string {
	if text == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(text) + 16)
	runes := []rune(text)
	for i, r := range runes {
		b.WriteRune(r)
		if i == len(runes)-1 {
			continue
		}
		switch r {
		case '=', '/', '_', ':', '.', ')':
			b.WriteRune('\u200b')
		}
	}
	return b.String()
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func trimHomepage(url string) string {
	s := strings.TrimPrefix(url, "https://")
	s = strings.TrimPrefix(s, "http://")
	return strings.TrimSuffix(s, "/")
}

// isSafeHomepageURL returns true only for absolute http/https URLs with a non-empty host.
func isSafeHomepageURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return false
	}
	return u.Host != "" && u.Hostname() != ""
}

// isSafeDesktopID returns true only for a bare desktop entry filename without
// path separators, parent-directory traversal, leading flags, or control chars.
func isSafeDesktopID(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "." || trimmed == ".." {
		return false
	}
	if strings.HasPrefix(trimmed, "-") {
		return false
	}
	if strings.ContainsAny(trimmed, `/\`) || strings.Contains(trimmed, "..") {
		return false
	}
	for _, r := range trimmed {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func monogramFor(pname string) string {
	var b strings.Builder
	for _, r := range pname {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 2 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "?"
	}
	return strings.ToUpper(b.String())
}

func dedentCode(text string) (string, int) {
	// Preserve first line's leading indentation if the raw block started with newline + spaces.
	raw := strings.TrimRight(text, " \t\r\n")
	raw = strings.TrimPrefix(raw, "\n")
	raw = strings.TrimPrefix(raw, "\r\n")
	if raw == "" {
		return "", 0
	}
	lines := strings.Split(raw, "\n")
	minIndent := -1
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		indent := 0
		for indent < len(ln) && (ln[indent] == ' ' || ln[indent] == '\t') {
			indent++
		}
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent > 0 {
		for i, ln := range lines {
			if len(ln) >= minIndent {
				lines[i] = ln[minIndent:]
			} else {
				lines[i] = strings.TrimLeft(ln, " \t")
			}
		}
	}
	return strings.Join(lines, "\n"), len(lines)
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// orderedPackagePrograms returns the deduplicated list of executable names for
// pkg with mainProgram placed first when present.
func orderedPackagePrograms(pkg Package) ([]string, string) {
	mainProg := strings.TrimSpace(strVal(pkg.MainProgram))
	seen := make(map[string]struct{}, len(pkg.Programs)+1)
	out := make([]string, 0, len(pkg.Programs)+1)
	if mainProg != "" {
		seen[mainProg] = struct{}{}
		out = append(out, mainProg)
	}
	for _, raw := range pkg.Programs {
		name := strings.TrimSpace(raw)
		if name == "" {
			continue
		}
		if _, dup := seen[name]; dup {
			continue
		}
		seen[name] = struct{}{}
		out = append(out, name)
	}
	return out, mainProg
}

func isAllDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// parsePackagePosition parses a normalized "path/to/file.nix:123" (or path-only)
// position string, rejecting absolute paths, control characters, and traversal.
func parsePackagePosition(raw string) (relPath, line string, ok bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", "", false
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] < 0x20 || trimmed[i] == 0x7f {
			return "", "", false
		}
	}

	rel := trimmed
	if idx := strings.LastIndexByte(trimmed, ':'); idx > 0 {
		candidateLine := trimmed[idx+1:]
		if isAllDigits(candidateLine) {
			rel = trimmed[:idx]
			line = candidateLine
		}
	}
	if rel == "" || strings.HasPrefix(rel, "/") || strings.Contains(rel, "\\") {
		return "", "", false
	}

	clean := path.Clean(rel)
	if clean == "." || clean == "" || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", "", false
	}
	return clean, line, true
}

func isSafeGitRev(rev string) bool {
	trimmed := strings.TrimSpace(rev)
	if trimmed == "" || strings.EqualFold(trimmed, "unknown") {
		return false
	}
	for i := 0; i < len(trimmed); i++ {
		ch := trimmed[i]
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')) {
			return false
		}
	}
	return true
}

// upstreamSourceURL builds a pinned Nixpkgs GitHub blob URL for an upstream
// package position and validates it with isSafeHomepageURL.
func upstreamSourceURL(position, fullRev, shortRev string) string {
	relPath, line, ok := parsePackagePosition(position)
	if !ok {
		return ""
	}
	rev := strings.TrimSpace(fullRev)
	if !isSafeGitRev(rev) {
		rev = strings.TrimSpace(shortRev)
	}
	if !isSafeGitRev(rev) {
		return ""
	}

	parts := strings.Split(relPath, "/")
	for i, seg := range parts {
		parts[i] = url.PathEscape(seg)
	}
	rawURL := "https://github.com/NixOS/nixpkgs/blob/" + rev + "/" + strings.Join(parts, "/")
	if line != "" {
		rawURL += "#L" + line
	}
	if !isSafeHomepageURL(rawURL) {
		return ""
	}
	return rawURL
}

// localSourcePath resolves a local package position against repoRoot while
// ensuring the resulting path stays within repoRoot.
func localSourcePath(repoRoot, position string) (string, bool) {
	root := strings.TrimSpace(repoRoot)
	if root == "" {
		return "", false
	}
	relPath, _, ok := parsePackagePosition(position)
	if !ok {
		return "", false
	}
	cleanRoot := filepath.Clean(root)
	absPath := filepath.Join(cleanRoot, filepath.FromSlash(relPath))
	relCheck, err := filepath.Rel(cleanRoot, absPath)
	if err != nil || relCheck == "." || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(filepath.Separator)) {
		return "", false
	}
	return absPath, true
}

// localModulePath resolves a repo-relative module file or directory against
// repoRoot while ensuring the target stays within repoRoot. When the resolved
// path is a directory containing default.nix, it resolves directly to that
// default.nix file. Returns ok=false if repoRoot is empty, the path is unsafe,
// or the target does not exist on disk.
func localModulePath(repoRoot, rawModule string) (absPath, displayPath string, ok bool) {
	relPath, _, valid := parsePackagePosition(rawModule)
	if !valid {
		return "", "", false
	}
	resolved, inRepo := localSourcePath(repoRoot, relPath)
	if !inRepo {
		return "", relPath, false
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", relPath, false
	}
	if info.IsDir() {
		defaultNix := filepath.Join(resolved, "default.nix")
		if defInfo, err := os.Stat(defaultNix); err == nil && !defInfo.IsDir() {
			return defaultNix, path.Join(relPath, "default.nix"), true
		}
	}
	return resolved, relPath, true
}

package main

import (
	"net/url"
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

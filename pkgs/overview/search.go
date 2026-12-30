package main

import (
	"strings"
)

type parsedQuery struct {
	positive []string
	negative []string
}

func (q parsedQuery) isEmpty() bool {
	return len(q.positive) == 0 && len(q.negative) == 0
}

// normalizeSeparators folds underscores to dashes so queries like
// "ungoogled_chromium" match "ungoogled-chromium" and vice versa.
func normalizeSeparators(s string) string {
	if !strings.ContainsRune(s, '_') {
		return s
	}
	return strings.ReplaceAll(s, "_", "-")
}

// stripNixSuffix removes a trailing ".nix" extension from module paths so
// searching "nix" does not incidentally match every .nix file path.
func stripNixSuffix(mod string) string {
	if strings.HasSuffix(mod, ".nix") {
		return strings.TrimSuffix(mod, ".nix")
	}
	return mod
}

// parseSearchQuery splits raw whitespace-separated terms into positive terms
// and -term exclusions, ignoring bare "-" tokens.
func parseSearchQuery(raw string) parsedQuery {
	fields := strings.Fields(strings.ToLower(strings.TrimSpace(raw)))
	if len(fields) == 0 {
		return parsedQuery{}
	}
	var q parsedQuery
	for _, tok := range fields {
		if strings.HasPrefix(tok, "-") {
			neg := strings.TrimPrefix(tok, "-")
			if neg == "" {
				continue
			}
			q.negative = append(q.negative, normalizeSeparators(neg))
			continue
		}
		q.positive = append(q.positive, normalizeSeparators(tok))
	}
	return q
}

type pkgSearchFields struct {
	pname        string
	mainProgram  string
	programs     []string
	descRaw      string
	descLoc      string
	version      string
	module       string
	section      string
	sectionLabel string
	license      string
	scope        string
}

func buildPkgSearchFields(pkg Package, desc, secLabel, scopeTerms string) pkgSearchFields {
	norm := func(s string) string {
		return normalizeSeparators(strings.ToLower(strings.TrimSpace(s)))
	}
	progs := make([]string, 0, len(pkg.Programs))
	for _, p := range pkg.Programs {
		if np := norm(p); np != "" {
			progs = append(progs, np)
		}
	}
	return pkgSearchFields{
		pname:        norm(pkg.Pname),
		mainProgram:  norm(strVal(pkg.MainProgram)),
		programs:     progs,
		descRaw:      norm(strVal(pkg.Description)),
		descLoc:      norm(desc),
		version:      norm(strVal(pkg.Version)),
		module:       norm(stripNixSuffix(strVal(pkg.Module))),
		section:      norm(pkg.Section),
		sectionLabel: norm(secLabel),
		license:      norm(strings.Join(pkg.License, " ")),
		scope:        norm(scopeTerms),
	}
}

func isWordBoundaryChar(b byte) bool {
	return b == '-' || b == '_' || b == ' ' || b == '/' || b == '.' || b == ':' || b == '(' || b == ')'
}

func containsWordBoundary(text, term string) bool {
	if text == "" || term == "" {
		return false
	}
	offset := 0
	for {
		idx := strings.Index(text[offset:], term)
		if idx < 0 {
			return false
		}
		pos := offset + idx
		leftOK := pos == 0 || isWordBoundaryChar(text[pos-1])
		end := pos + len(term)
		rightOK := end == len(text) || isWordBoundaryChar(text[end])
		if leftOK && rightOK {
			return true
		}
		offset = pos + 1
		if offset >= len(text) {
			return false
		}
	}
}

func scoreFieldTerm(f pkgSearchFields, term string) float64 {
	var best float64

	// Exact pname or mainProgram match (highest weight, modeled on NixOS Search).
	if f.pname == term || (f.mainProgram != "" && f.mainProgram == term) {
		best = 127.0
	}

	// Exact match on a provided program name.
	if best < 100.0 {
		for _, p := range f.programs {
			if p == term {
				best = 100.0
				break
			}
		}
	}

	// Prefix match on pname or mainProgram.
	if best < 20.0 {
		if strings.HasPrefix(f.pname, term) || (f.mainProgram != "" && strings.HasPrefix(f.mainProgram, term)) {
			best = 20.0
		}
	}

	// Prefix match on any provided program.
	if best < 16.0 {
		for _, p := range f.programs {
			if strings.HasPrefix(p, term) {
				best = 16.0
				break
			}
		}
	}

	// Word-boundary match in pname, mainProgram, or programs.
	if best < 12.0 {
		if containsWordBoundary(f.pname, term) || containsWordBoundary(f.mainProgram, term) {
			best = 12.0
		} else {
			for _, p := range f.programs {
				if containsWordBoundary(p, term) {
					best = 12.0
					break
				}
			}
		}
	}

	// Substring match in pname, mainProgram, or programs.
	if best < 8.0 {
		if strings.Contains(f.pname, term) || strings.Contains(f.mainProgram, term) {
			best = 8.0
		} else {
			for _, p := range f.programs {
				if strings.Contains(p, term) {
					best = 8.0
					break
				}
			}
		}
	}

	// Word-boundary match in description.
	if best < 5.0 {
		if containsWordBoundary(f.descRaw, term) || containsWordBoundary(f.descLoc, term) {
			best = 5.0
		}
	}

	// Substring match in description.
	if best < 3.0 {
		if strings.Contains(f.descRaw, term) || strings.Contains(f.descLoc, term) {
			best = 3.0
		}
	}

	// Secondary metadata fields (module without .nix, section, scope, license, version).
	if best < 1.5 {
		if strings.Contains(f.module, term) ||
			strings.Contains(f.section, term) ||
			strings.Contains(f.sectionLabel, term) ||
			strings.Contains(f.scope, term) ||
			strings.Contains(f.license, term) ||
			strings.Contains(f.version, term) {
			best = 1.5
		}
	}

	return best
}

func termMatchesAnyField(f pkgSearchFields, term string) bool {
	return scoreFieldTerm(f, term) > 0
}

// scorePkgSearch evaluates whether f matches parsed query q and returns its
// relevance score. Shorter pname values receive a small tiebreaker bonus.
func scorePkgSearch(f pkgSearchFields, q parsedQuery) (float64, bool) {
	if q.isEmpty() {
		return 0, true
	}
	for _, neg := range q.negative {
		if termMatchesAnyField(f, neg) {
			return 0, false
		}
	}
	if len(q.positive) == 0 {
		return 0, true
	}
	var total float64
	for _, term := range q.positive {
		s := scoreFieldTerm(f, term)
		if s == 0 {
			return 0, false
		}
		total += s
	}
	// Shorter pname tiebreaker (strictly < 1.0 so it never overrides field tiers).
	total += 1.0 / float64(len(f.pname)+2)
	return total, true
}

func matchesScopeFilter(pkg Package, filter string) bool {
	if filter == "" || filter == scopeAll {
		return true
	}
	sc := effectiveScope(pkg)
	switch filter {
	case scopeHome:
		return sc == scopeHome || sc == scopeBoth
	case scopeSystem:
		return sc == scopeSystem || sc == scopeBoth
	default:
		return true
	}
}

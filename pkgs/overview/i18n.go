package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/text/language"
)

type LocaleInfo struct {
	Code string
	Name string
}

type I18n struct {
	packs        map[string]map[string]any
	flat         map[string]map[string]string
	settings     map[string]map[string]string
	descriptions map[string]map[string]string
	languages    []LocaleInfo

	mu          sync.RWMutex
	autoDesc    map[string]map[string]TranslatedEntry
	autoDescVer atomic.Uint64
}

// flattenI18nMap flattens nested translation objects into dot-separated keys
// for T lookups. Top-level "__meta" and "descriptions" are skipped because
// they are read via dedicated fields, while keys containing "." (such as
// "git.enable" under "settings") are skipped so flat setting keys are served
// only through TS without colliding with dot-separated paths. Dot-free keys
// under "settings" (e.g. "settings.title", "settings.lead") remain in flat.
func flattenI18nMap(prefix string, m map[string]any, out map[string]string) {
	for k, v := range m {
		if prefix == "" && (k == "__meta" || k == "descriptions") {
			continue
		}
		if strings.Contains(k, ".") {
			continue
		}
		full := k
		if prefix != "" {
			full = prefix + "." + k
		}
		switch x := v.(type) {
		case string:
			out[full] = x
		case map[string]any:
			flattenI18nMap(full, x, out)
		}
	}
}

//go:embed i18n/*.json
var embeddedI18n embed.FS

func extractStringMap(doc map[string]any, section string, trimCheck bool) map[string]string {
	raw, ok := doc[section].(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]string, len(raw))
	for k, v := range raw {
		s, ok := v.(string)
		if !ok {
			continue
		}
		if trimCheck {
			if strings.TrimSpace(s) == "" {
				continue
			}
		} else if s == "" {
			continue
		}
		out[k] = s
	}
	return out
}

func (tr *I18n) loadPackFile(filename string) error {
	raw, err := embeddedI18n.ReadFile("i18n/" + filename)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("i18n/%s: %w", filename, err)
	}
	meta, _ := doc["__meta"].(map[string]any)
	code, _ := meta["code"].(string)
	name, _ := meta["name"].(string)
	if code == "" {
		code = strings.TrimSuffix(filename, ".json")
	}
	if name == "" {
		name = code
	}
	tr.packs[code] = doc
	flat := make(map[string]string)
	flattenI18nMap("", doc, flat)
	tr.flat[code] = flat
	if sMap := extractStringMap(doc, "settings", false); sMap != nil {
		tr.settings[code] = sMap
	}
	if dMap := extractStringMap(doc, "descriptions", true); dMap != nil {
		tr.descriptions[code] = dMap
	}
	tr.languages = append(tr.languages, LocaleInfo{Code: code, Name: name})
	return nil
}

func loadI18n() (*I18n, error) {
	entries, err := fs.ReadDir(embeddedI18n, "i18n")
	if err != nil {
		return nil, err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	res := &I18n{
		packs:        make(map[string]map[string]any),
		flat:         make(map[string]map[string]string),
		settings:     make(map[string]map[string]string),
		descriptions: make(map[string]map[string]string),
		autoDesc:     make(map[string]map[string]TranslatedEntry),
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if err := res.loadPackFile(entry.Name()); err != nil {
			return nil, err
		}
	}
	if len(res.languages) == 0 {
		return nil, fmt.Errorf("no language packs loaded")
	}
	return res, nil
}

func (tr *I18n) Languages() []LocaleInfo {
	return tr.languages
}

func (tr *I18n) HasLocale(code string) bool {
	_, ok := tr.packs[code]
	return ok
}

func (tr *I18n) DefaultLocale() string {
	if tr.HasLocale("zh") {
		return "zh"
	}
	return tr.languages[0].Code
}

// bcp47Locale maps Overview's short locale codes to valid BCP 47 tags for
// MyGo's locale registry and root text shaping, falling back to "en" on
// invalid or unknown tags.
func bcp47Locale(code string) string {
	c := strings.TrimSpace(code)
	switch strings.ToLower(c) {
	case "zh":
		return "zh-Hans"
	case "en":
		return "en"
	case "":
		return "en"
	}
	tag, err := language.Parse(c)
	if err != nil || tag == language.Und {
		return "en"
	}
	base, _ := tag.Base()
	if base.String() == "und" {
		return "en"
	}
	return tag.String()
}

// MyGoLanguages returns the supported BCP 47 language tags in priority order
// with DefaultLocale() first.
func (tr *I18n) MyGoLanguages() []string {
	if len(tr.languages) == 0 {
		return []string{"en"}
	}
	seen := make(map[string]bool, len(tr.languages))
	out := make([]string, 0, len(tr.languages))
	add := func(code string) {
		tag := bcp47Locale(code)
		if !seen[tag] {
			seen[tag] = true
			out = append(out, tag)
		}
	}
	add(tr.DefaultLocale())
	for _, lang := range tr.languages {
		add(lang.Code)
	}
	return out
}

func lookupWithFallback(byLocale map[string]map[string]string, locale, key string) string {
	if s := byLocale[locale][key]; s != "" {
		return s
	}
	if locale != "en" {
		return byLocale["en"][key]
	}
	return ""
}

func (tr *I18n) T(locale, key string, vars map[string]any) string {
	raw := lookupWithFallback(tr.flat, locale, key)
	if raw == "" {
		return key
	}
	for k, v := range vars {
		raw = strings.ReplaceAll(raw, "{"+k+"}", fmt.Sprint(v))
	}
	return raw
}

// TS looks up flat setting keys (e.g. "git.user.name") under the pack's
// "settings" map without splitting on dots.
func (tr *I18n) TS(locale, key string) string {
	if s := lookupWithFallback(tr.settings, locale, key); s != "" {
		return s
	}
	return key
}

func (tr *I18n) staticDescription(locale, pname string) string {
	return tr.descriptions[locale][pname]
}

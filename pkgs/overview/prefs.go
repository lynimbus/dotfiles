package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

// SortMode controls the package ordering within each scenario section.
type SortMode string

const (
	SortDefault    SortMode = "default"
	SortNameAsc    SortMode = "name-asc"
	SortNameDesc   SortMode = "name-desc"
	SortLocalFirst SortMode = "local-first"
)

func normalizeSortMode(mode SortMode) SortMode {
	switch mode {
	case SortDefault, SortNameAsc, SortNameDesc, SortLocalFirst:
		return mode
	default:
		return SortDefault
	}
}

type UserPrefs struct {
	Locale                    string    `json:"locale"`
	Theme                     ThemeMode `json:"theme"`
	Sort                      SortMode  `json:"sort"`
	KeepNoticesOpen           bool      `json:"keepNoticesOpen,omitempty"`
	DisableSingleKeyShortcuts bool      `json:"disableSingleKeyShortcuts,omitempty"`
}

func defaultPrefs() UserPrefs {
	return UserPrefs{
		Theme: ThemeAuto,
		Sort:  SortDefault,
	}
}

func prefsPath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "overview", "prefs.json")
}

func loadPrefs() UserPrefs {
	p := prefsPath()
	if p == "" {
		return defaultPrefs()
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return defaultPrefs()
	}
	var out UserPrefs
	if json.Unmarshal(raw, &out) != nil {
		return defaultPrefs()
	}
	if out.Theme != ThemeAuto && out.Theme != ThemeLight && out.Theme != ThemeDark {
		out.Theme = ThemeAuto
	}
	out.Sort = normalizeSortMode(out.Sort)
	return out
}

func savePrefs(prefs UserPrefs) {
	p := prefsPath()
	if p == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return
	}
	raw, err := json.MarshalIndent(prefs, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(p, raw, 0o644)
}

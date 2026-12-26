package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type UserPrefs struct {
	Locale          string    `json:"locale"`
	Theme           ThemeMode `json:"theme"`
	KeepNoticesOpen bool      `json:"keepNoticesOpen,omitempty"`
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
		return UserPrefs{Theme: ThemeAuto}
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return UserPrefs{Theme: ThemeAuto}
	}
	var out UserPrefs
	if json.Unmarshal(raw, &out) != nil {
		return UserPrefs{Theme: ThemeAuto}
	}
	if out.Theme != ThemeAuto && out.Theme != ThemeLight && out.Theme != ThemeDark {
		out.Theme = ThemeAuto
	}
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

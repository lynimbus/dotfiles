package main

import (
	"os"
	"testing"
)

func TestPrefsLoadAndSave(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("HOME", cfgDir)

	// Missing prefs.json falls back to ThemeAuto and SortDefault.
	if got := loadPrefs(); got != defaultPrefs() {
		t.Fatalf("missing prefs: got %+v, want %+v", got, defaultPrefs())
	}

	// Round-trip valid preferences including Sort, KeepNoticesOpen, and DisableSingleKeyShortcuts.
	want := UserPrefs{
		Locale:                    "en",
		Theme:                     ThemeDark,
		Sort:                      SortLocalFirst,
		KeepNoticesOpen:           true,
		DisableSingleKeyShortcuts: true,
	}
	savePrefs(want)
	if got := loadPrefs(); got != want {
		t.Fatalf("round-trip prefs: got %+v, want %+v", got, want)
	}

	// Legacy prefs.json without disableSingleKeyShortcuts defaults safely to false.
	p := prefsPath()
	if err := os.WriteFile(p, []byte(`{"locale":"zh","theme":"dark","sort":"name-asc","keepNoticesOpen":true}`), 0o644); err != nil {
		t.Fatalf("write legacy prefs: %v", err)
	}
	wantLegacy := UserPrefs{Locale: "zh", Theme: ThemeDark, Sort: SortNameAsc, KeepNoticesOpen: true, DisableSingleKeyShortcuts: false}
	if got := loadPrefs(); got != wantLegacy {
		t.Fatalf("legacy prefs: got %+v, want %+v", got, wantLegacy)
	}

	// Invalid theme and sort normalize to defaults while preserving locale.
	if err := os.WriteFile(p, []byte(`{"locale":"zh","theme":"sepia","sort":"bogus"}`), 0o644); err != nil {
		t.Fatalf("write invalid theme/sort prefs: %v", err)
	}
	if got := loadPrefs(); got != (UserPrefs{Locale: "zh", Theme: ThemeAuto, Sort: SortDefault}) {
		t.Fatalf("invalid theme/sort prefs: got %+v, want {Locale:zh Theme:auto Sort:default}", got)
	}

	// Corrupt JSON falls back to default prefs.
	if err := os.WriteFile(p, []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write corrupt prefs: %v", err)
	}
	if got := loadPrefs(); got != defaultPrefs() {
		t.Fatalf("corrupt prefs: got %+v, want %+v", got, defaultPrefs())
	}
}

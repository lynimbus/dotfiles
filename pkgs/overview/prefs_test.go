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

	// Round-trip valid preferences including Sort and KeepNoticesOpen.
	want := UserPrefs{Locale: "en", Theme: ThemeDark, Sort: SortLocalFirst, KeepNoticesOpen: true}
	savePrefs(want)
	if got := loadPrefs(); got != want {
		t.Fatalf("round-trip prefs: got %+v, want %+v", got, want)
	}

	// Invalid theme and sort normalize to defaults while preserving locale.
	p := prefsPath()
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

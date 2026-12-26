package main

import (
	"os"
	"testing"
)

func TestPrefsLoadAndSave(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	t.Setenv("HOME", cfgDir)

	// Missing prefs.json falls back to ThemeAuto.
	if got := loadPrefs(); got != (UserPrefs{Theme: ThemeAuto}) {
		t.Fatalf("missing prefs: got %+v, want ThemeAuto default", got)
	}

	// Round-trip valid preferences including KeepNoticesOpen.
	want := UserPrefs{Locale: "en", Theme: ThemeDark, KeepNoticesOpen: true}
	savePrefs(want)
	if got := loadPrefs(); got != want {
		t.Fatalf("round-trip prefs: got %+v, want %+v", got, want)
	}

	// Invalid theme normalizes to ThemeAuto while preserving locale.
	p := prefsPath()
	if err := os.WriteFile(p, []byte(`{"locale":"zh","theme":"sepia"}`), 0o644); err != nil {
		t.Fatalf("write invalid theme prefs: %v", err)
	}
	if got := loadPrefs(); got != (UserPrefs{Locale: "zh", Theme: ThemeAuto}) {
		t.Fatalf("invalid theme prefs: got %+v, want {Locale:zh Theme:auto}", got)
	}

	// Corrupt JSON falls back to ThemeAuto default.
	if err := os.WriteFile(p, []byte("{not-json"), 0o644); err != nil {
		t.Fatalf("write corrupt prefs: %v", err)
	}
	if got := loadPrefs(); got != (UserPrefs{Theme: ThemeAuto}) {
		t.Fatalf("corrupt prefs: got %+v, want ThemeAuto default", got)
	}
}

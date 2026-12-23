package main

import (
	"regexp"
	"strings"
	"testing"
)

func TestI18nCompleteness(t *testing.T) {
	tr, err := loadI18n()
	if err != nil {
		t.Fatalf("loadI18n: %v", err)
	}

	var collectKeys func(prefix string, m map[string]any, out map[string]bool)
	collectKeys = func(prefix string, m map[string]any, out map[string]bool) {
		for k, v := range m {
			if k == "__meta" || k == "descriptions" {
				continue
			}
			full := k
			if prefix != "" {
				full = prefix + "." + k
			}
			if sub, ok := v.(map[string]any); ok {
				collectKeys(full, sub, out)
			} else {
				out[full] = true
			}
		}
	}

	enKeys := make(map[string]bool)
	collectKeys("", tr.packs["en"], enKeys)

	for _, lang := range tr.Languages() {
		if lang.Code == "en" {
			continue
		}
		packKeys := make(map[string]bool)
		collectKeys("", tr.packs[lang.Code], packKeys)
		for k := range enKeys {
			if !packKeys[k] {
				t.Errorf("i18n/%s.json missing key %q present in en.json", lang.Code, k)
			}
		}
		for k := range packKeys {
			if !enKeys[k] {
				t.Errorf("i18n/%s.json has orphan key %q absent from en.json", lang.Code, k)
			}
		}
	}
}

func TestNoRawSettingKeysAndDescriptionsComplete(t *testing.T) {
	app := mustTestApp(t)
	rawKeyRe := regexp.MustCompile(`^[a-z]+(\.[a-z-]+)+$`)

	for _, code := range []string{"zh", "en"} {
		app.setLocale(code)
		panels := app.filteredSettingsPanels()
		if len(panels) < 14 {
			t.Fatalf("locale %s: expected at least 14 settings panels, got %d", code, len(panels))
		}
		for _, pan := range panels {
			if rawKeyRe.MatchString(app.ts(pan.Key)) {
				t.Errorf("locale %s: raw panel title key %q", code, pan.Key)
			}
			for _, row := range pan.Rows {
				label := app.ts(row.Key)
				if rawKeyRe.MatchString(label) {
					t.Errorf("locale %s: raw setting key leaked: %q -> %q", code, row.Key, label)
				}
			}
		}
		for _, sec := range app.snap.Sections {
			for _, pkg := range sec.Items {
				if strings.TrimSpace(app.describe(pkg)) == "" {
					t.Errorf("locale %s: blank description for %q", code, pkg.Pname)
				}
			}
		}
	}
}

func TestI18nFlatLookupsAndAutoDescVersion(t *testing.T) {
	tr, err := loadI18n()
	if err != nil {
		t.Fatalf("loadI18n: %v", err)
	}

	if got := tr.T("en", "nav.installed", nil); got != "Installed" {
		t.Fatalf("expected en nav.installed=Installed, got %q", got)
	}
	if got := tr.T("en", "missing.key.path", nil); got != "missing.key.path" {
		t.Fatalf("expected missing key fallback, got %q", got)
	}
	if got := tr.TS("en", "core.tag"); got != "modules/core" {
		t.Fatalf("expected en TS core.tag=modules/core, got %q", got)
	}
	if got := tr.TS("en", "no.such.setting"); got != "no.such.setting" {
		t.Fatalf("expected missing TS key fallback, got %q", got)
	}

	v0 := tr.AutoDescVersion()
	tr.SetAutoDescription("zh", "demo-pkg", "Demo tool", "演示工具")
	v1 := tr.AutoDescVersion()
	if v1 <= v0 {
		t.Fatalf("expected AutoDescVersion to increment on SetAutoDescription: before=%d after=%d", v0, v1)
	}

	cacheFile := t.TempDir() + "/translations-zh.json"
	if err := saveTranslationCache(cacheFile, tr.SnapshotAutoDescriptions("zh")); err != nil {
		t.Fatalf("saveTranslationCache: %v", err)
	}
	tr2, err := loadI18n()
	if err != nil {
		t.Fatalf("loadI18n: %v", err)
	}
	v2Before := tr2.AutoDescVersion()
	tr2.LoadAutoDescriptions("zh", cacheFile)
	v2After := tr2.AutoDescVersion()
	if v2After <= v2Before {
		t.Fatalf("expected AutoDescVersion to increment on LoadAutoDescriptions: before=%d after=%d", v2Before, v2After)
	}
}

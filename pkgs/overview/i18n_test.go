package main

import (
	"reflect"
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
	rawKeyRe := regexp.MustCompile(`^[a-z][a-zA-Z0-9-]*(\.[a-zA-Z0-9-]+)+$`)

	requiredGitKeys := []string{
		"git.diff.colorMoved",
		"git.init.defaultBranch",
		"git.push.autoSetupRemote",
	}

	for _, code := range []string{"zh", "en"} {
		app.setLocale(code)
		panels := app.filteredSettingsPanels()
		if len(panels) < 14 {
			t.Fatalf("locale %s: expected at least 14 settings panels, got %d", code, len(panels))
		}
		seenGitKeys := make(map[string]string)
		for _, pan := range panels {
			if rawKeyRe.MatchString(app.ts(pan.Key)) {
				t.Errorf("locale %s: raw panel title key %q", code, pan.Key)
			}
			for _, row := range pan.Rows {
				label := app.ts(row.Key)
				if rawKeyRe.MatchString(label) {
					t.Errorf("locale %s: raw setting key leaked: %q -> %q", code, row.Key, label)
				}
				seenGitKeys[row.Key] = label
			}
		}
		for _, k := range requiredGitKeys {
			label, ok := seenGitKeys[k]
			if !ok {
				t.Errorf("locale %s: expected setting row %q in filteredSettingsPanels", code, k)
			} else if label == k {
				t.Errorf("locale %s: setting %q was not translated", code, k)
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

func TestLocalizedTileStateBootloaderAndUnusedKeysRemoved(t *testing.T) {
	app := mustTestApp(t)

	// tile.state in zh must be localized Chinese, not English "state version".
	if got := app.tr.T("zh", "tile.state", nil); got == "state version" || got == "tile.state" {
		t.Fatalf("expected localized zh tile.state, got %q", got)
	}

	// core.bootloader renders localized strings for tokens and legacy values.
	cases := []struct {
		locale string
		raw    string
		want   string
	}{
		{"en", "systemd-boot-boot-counting", "systemd-boot (boot counting)"},
		{"zh", "systemd-boot-boot-counting", "systemd-boot（启动计数）"},
		{"en", "systemd-boot (boot counting)", "systemd-boot (boot counting)"},
		{"zh", "systemd-boot (boot counting)", "systemd-boot（启动计数）"},
		{"en", "systemd-boot", "systemd-boot"},
		{"zh", "systemd-boot", "systemd-boot"},
		{"en", "other", "other"},
		{"zh", "other", "其他"},
		{"zh", "custom-loader", "custom-loader"},
	}
	for _, tc := range cases {
		app.setLocale(tc.locale)
		if got := app.formatBootloader(tc.raw); got != tc.want {
			t.Errorf("formatBootloader(%q, %q) = %q, want %q", tc.locale, tc.raw, got, tc.want)
		}
	}

	// Verify 14 unused keys are removed from both en and zh packs.
	removedUI := []string{
		"nav.system",
		"nav.overview",
		"detail.version",
	}
	removedSettings := []string{
		"git.diff",
		"git.fetch",
		"git.init",
		"git.merge",
		"git.pull",
		"git.push",
		"git.rerere",
		"git.user",
	}
	for _, code := range []string{"en", "zh"} {
		for _, k := range removedUI {
			if _, ok := app.tr.flat[code][k]; ok {
				t.Errorf("locale %s: unused UI key %q should be removed", code, k)
			}
		}
		for _, k := range removedSettings {
			if _, ok := app.tr.settings[code][k]; ok {
				t.Errorf("locale %s: unused setting key %q should be removed", code, k)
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

func TestTSEnglishFallback(t *testing.T) {
	tr := &I18n{
		settings: map[string]map[string]string{
			"en": {
				"git.enable":    "enable",
				"git.user.name": "user name",
			},
			"zh": {
				"git.enable": "启用",
			},
		},
	}

	if got := tr.TS("zh", "git.enable"); got != "启用" {
		t.Fatalf("localized TS: got %q, want %q", got, "启用")
	}
	if got := tr.TS("zh", "git.user.name"); got != "user name" {
		t.Fatalf("TS English fallback: got %q, want %q", got, "user name")
	}
	if got := tr.TS("ja", "git.user.name"); got != "user name" {
		t.Fatalf("TS unknown locale English fallback: got %q, want %q", got, "user name")
	}
	if got := tr.TS("zh", "missing.key"); got != "missing.key" {
		t.Fatalf("TS missing key fallback: got %q, want %q", got, "missing.key")
	}
}

func TestFlattenI18nMapKeyFiltering(t *testing.T) {
	doc := map[string]any{
		"__meta": map[string]any{
			"code": "en",
			"name": "English",
		},
		"descriptions": map[string]any{
			"yazi": "Terminal file manager",
		},
		"app": map[string]any{
			"title": "Overview",
		},
		"settings": map[string]any{
			"title":      "Settings",
			"lead":       "Configured modules",
			"git.enable": "enable",
		},
	}

	got := make(map[string]string)
	flattenI18nMap("", doc, got)

	if got["app.title"] != "Overview" {
		t.Errorf("app.title = %q, want %q", got["app.title"], "Overview")
	}
	if got["settings.title"] != "Settings" {
		t.Errorf("settings.title = %q, want %q", got["settings.title"], "Settings")
	}
	if got["settings.lead"] != "Configured modules" {
		t.Errorf("settings.lead = %q, want %q", got["settings.lead"], "Configured modules")
	}
	for _, skipped := range []string{"__meta.code", "__meta.name", "descriptions.yazi", "settings.git.enable"} {
		if v, ok := got[skipped]; ok {
			t.Errorf("expected key %q to be skipped, got %q", skipped, v)
		}
	}
}

func TestBCP47LocaleAndMyGoSync(t *testing.T) {
	t.Run("bcp47Locale-mapping-and-fallback", func(t *testing.T) {
		cases := []struct {
			in   string
			want string
		}{
			{"zh", "zh-Hans"},
			{"ZH", "zh-Hans"},
			{"en", "en"},
			{"zh-Hant-TW", "zh-Hant-TW"},
			{"ja", "ja"},
			{"", "en"},
			{"   ", "en"},
			{"und", "en"},
			{"not a valid tag!!!", "en"},
		}
		for _, tc := range cases {
			if got := bcp47Locale(tc.in); got != tc.want {
				t.Errorf("bcp47Locale(%q) = %q, want %q", tc.in, got, tc.want)
			}
		}
	})

	t.Run("MyGoLanguages-default-first", func(t *testing.T) {
		tr, err := loadI18n()
		if err != nil {
			t.Fatalf("loadI18n: %v", err)
		}
		got := tr.MyGoLanguages()
		want := []string{"zh-Hans", "en"}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("MyGoLanguages() = %v, want %v", got, want)
		}
	})

	t.Run("setLocale-sync-callback-and-builtin-controls", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		var synced []string
		app.syncLocaleFunc = func(tag string) {
			synced = append(synced, tag)
			tt.SetLocale(tag)
		}
		// Apply initial locale to Tester just as main() does with mygo.App.SetLocale.
		tt.SetLocale(bcp47Locale(app.locale))
		app.query = "git"
		tt.Frame()

		hasAccessName := func(want string) bool {
			_, ok := tt.Access(want)
			return ok
		}

		// Default locale is zh -> MyGo SearchField clear button should expose "清除".
		if app.locale != "zh" {
			t.Fatalf("expected default locale zh, got %q", app.locale)
		}
		if !hasAccessName("清除") {
			t.Fatalf("expected MyGo SearchField clear button accessible name %q in zh mode", "清除")
		}

		// Switch to en -> callback receives "en", clear button exposes "Clear".
		app.setLocale("en")
		tt.Frame()
		if !reflect.DeepEqual(synced, []string{"en"}) {
			t.Fatalf("expected syncLocaleFunc calls [en], got %v", synced)
		}
		if !hasAccessName("Clear") {
			t.Fatalf("expected MyGo SearchField clear button accessible name %q in en mode", "Clear")
		}

		// Switch back to zh -> callback receives "zh-Hans", clear button exposes "清除".
		app.setLocale("zh")
		tt.Frame()
		if !reflect.DeepEqual(synced, []string{"en", "zh-Hans"}) {
			t.Fatalf("expected syncLocaleFunc calls [en zh-Hans], got %v", synced)
		}
		if !hasAccessName("清除") {
			t.Fatalf("expected MyGo SearchField clear button accessible name %q after switching back to zh", "清除")
		}
	})
}

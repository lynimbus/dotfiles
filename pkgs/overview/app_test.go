package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestLayoutsAndNoHorizontalOverflow(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"wide-1440", 1440, 960},
		{"narrow-760", 760, 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app := mustTestApp(t)
			tt := newReducedMotionTester(app, tc.w, tc.h)
			if !tt.HasText(app.snap.Meta.Hostname) {
				t.Fatalf("missing hostname %q", app.snap.Meta.Hostname)
			}
			_, shown := app.filteredSections()
			if shown != app.snap.Total {
				t.Fatalf("expected %d packages shown, got %d", app.snap.Total, shown)
			}
			for _, a := range tt.AccessAll() {
				if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
					continue
				}
				if a.Bounds.X+a.Bounds.W > float32(tc.w)+2 {
					t.Errorf("%s: element %q overflows right edge: x=%.1f w=%.1f (win=%d)",
						tc.name, a.Name, a.Bounds.X, a.Bounds.W, tc.w)
				}
			}
		})
	}
}

func TestSearchFilterSettingsAndLanguageSwitch(t *testing.T) {
	t.Run("chinese-search", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Starts in Chinese by default.
		if app.locale != "zh" {
			t.Fatalf("expected initial locale zh, got %s", app.locale)
		}

		// Chinese description search: "文件管理器" must match localized zh.json descriptions (including yazi).
		app.query = "文件管理器"
		tt.Frame()
		secs, _ := app.filteredSections()
		var zhHits []string
		for _, s := range secs {
			for _, p := range s.Items {
				zhHits = append(zhHits, p.Pname)
			}
		}
		if !slices.Contains(zhHits, "yazi") {
			t.Fatalf("zh search '文件管理器': expected hit for yazi, got %v", zhHits)
		}
	})

	t.Run("empty-search", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		app.query = "zzzz-nothing-matches"
		tt.Frame()
		if !tt.HasText(app.t("empty.packages", nil)) {
			t.Fatalf("expected empty package message")
		}
		app.query = ""
		tt.Frame()
	})

	t.Run("local-filter", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Source filter: click the local-derivations Pudding tile.
		localTileLabel := fmt.Sprintf("%d %s", app.snap.Meta.LocalCount, app.t("tile.local", nil))
		if err := tt.Click(localTileLabel); err != nil {
			t.Fatalf("click local tile %q: %v", localTileLabel, err)
		}
		secs, localShown := app.filteredSections()
		if localShown != app.snap.Meta.LocalCount {
			t.Fatalf("expected %d local packages, got %d", app.snap.Meta.LocalCount, localShown)
		}
		for _, s := range secs {
			for _, p := range s.Items {
				if !p.Local {
					t.Errorf("non-local package %q appeared under local filter", p.Pname)
				}
			}
		}
		allTileLabel := fmt.Sprintf("%d %s", app.snap.Meta.PackageCount, app.t("tile.packages", nil))
		if err := tt.Click(allTileLabel); err != nil {
			t.Fatalf("click all tile %q: %v", allTileLabel, err)
		}
		if app.localOnly {
			t.Fatalf("expected localOnly=false after clicking packages tile")
		}
	})

	t.Run("settings-view-and-scenario-filter", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Switch to Settings view via Caramel segmented control.
		if err := tt.Click(app.t("nav.settings", nil)); err != nil {
			t.Fatalf("click settings tab: %v", err)
		}
		if app.viewMode != viewSettings {
			t.Fatalf("expected viewSettings, got %v", app.viewMode)
		}
		panelsBefore := len(app.filteredSettingsPanels())
		if panelsBefore < 14 {
			t.Fatalf("expected >= 14 settings panels, got %d", panelsBefore)
		}

		// Scenario filter narrows Settings view to that scenario's panels.
		if err := tt.Click(app.t("sections.gaming", nil)); err != nil {
			t.Fatalf("click gaming scenario in settings: %v", err)
		}
		if app.viewMode != viewSettings || app.sectionID != "gaming" {
			t.Fatalf("expected settings filtered to gaming, got view=%v section=%q", app.viewMode, app.sectionID)
		}
		if got := len(app.filteredSettingsPanels()); got != 1 {
			t.Fatalf("gaming scenario settings: expected 1 panel, got %d", got)
		}
		if err := tt.Click(app.t("nav.allSections", nil)); err != nil {
			t.Fatalf("click all scenarios in settings: %v", err)
		}
	})

	t.Run("settings-search", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		if err := tt.Click(app.t("nav.settings", nil)); err != nil {
			t.Fatalf("click settings tab: %v", err)
		}

		// Settings search keeps matching program's panel open.
		app.query = "jujutsu"
		tt.Frame()
		if got := len(app.filteredSettingsPanels()); got != 1 {
			t.Fatalf("settings search 'jujutsu': expected 1 panel, got %d", got)
		}
		app.query = "zzzz-nothing-matches"
		tt.Frame()
		if !tt.HasText(app.t("empty.settings", nil)) {
			t.Fatalf("expected empty settings message")
		}
		app.query = ""
		tt.Frame()
	})

	t.Run("language-switch", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		if err := tt.Click(app.t("nav.settings", nil)); err != nil {
			t.Fatalf("click settings tab: %v", err)
		}

		// Switch language to English via Caramel pill.
		if err := tt.Click("English"); err != nil {
			t.Fatalf("click English: %v", err)
		}
		if app.locale != "en" {
			t.Fatalf("expected locale en, got %s", app.locale)
		}
		if !tt.HasText("Settings") {
			t.Fatalf("expected English settings heading")
		}

		// Switch back to Installed view and test English search "editor".
		if err := tt.Click("Installed"); err != nil {
			t.Fatalf("click Installed: %v", err)
		}
		app.query = "editor"
		tt.Frame()
		_, editorHits := app.filteredSections()
		if editorHits == 0 || editorHits >= app.snap.Total {
			t.Fatalf("search 'editor': expected narrowed hits, got %d of %d", editorHits, app.snap.Total)
		}
	})
}

func TestDetailSheet(t *testing.T) {
	app := mustTestApp(t)
	tt := ui.NewTester(app.view, 1280, 900)

	// Open a package detail sheet directly and verify pop animation settles.
	pkg := app.snap.Sections[0].Items[0]
	app.selectedPkg = &pkg
	app.sheetOpenAt = tt.Now()
	tt.Frame()
	tt.Advance(800 * time.Millisecond)

	if !tt.HasText(pkg.Pname) {
		t.Fatalf("detail sheet missing package name %q", pkg.Pname)
	}
	if err := tt.Click(app.t("detail.copyName", nil)); err != nil {
		t.Fatalf("click copy name: %v", err)
	}
	if got := tt.Clipboard(); got != pkg.Pname {
		t.Fatalf("clipboard expected %q, got %q", pkg.Pname, got)
	}
	if hp := strVal(pkg.Homepage); hp != "" {
		if err := tt.Click(app.t("detail.openHomepage", nil)); err != nil {
			t.Fatalf("click open homepage: %v", err)
		}
		if !slices.Contains(tt.OpenedURLs(), hp) {
			t.Fatalf("expected opened URL %q, got %v", hp, tt.OpenedURLs())
		}
	}

	// Escape closes the detail sheet.
	tt.Key(0, ui.KeyEscape)
	if app.selectedPkg != nil {
		t.Fatalf("expected Escape to close detail sheet")
	}
}

func TestThemeContextMenuAndFishCodeBlock(t *testing.T) {
	t.Run("theme-cycling", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Theme cycle: auto -> dark -> light -> auto.
		if app.themeMode != ThemeAuto {
			t.Fatalf("expected ThemeAuto initially, got %v", app.themeMode)
		}
		if err := tt.Click(app.themeLabel()); err != nil {
			t.Fatalf("click theme cycle 1: %v", err)
		}
		if app.themeMode != ThemeDark {
			t.Fatalf("expected ThemeDark, got %v", app.themeMode)
		}
		if err := tt.Click(app.themeLabel()); err != nil {
			t.Fatalf("click theme cycle 2: %v", err)
		}
		if app.themeMode != ThemeLight {
			t.Fatalf("expected ThemeLight, got %v", app.themeMode)
		}
	})

	t.Run("context-menu-shelf-filter", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Context menu open & filter shelf action.
		pkg := app.snap.Sections[0].Items[0]
		app.menuPkg = &pkg
		app.menuOpenAt = tt.Now()
		app.menuX, app.menuY = 400, 300
		tt.Frame()
		if err := tt.Click(app.t("menu.viewShelf", nil)); err != nil {
			t.Fatalf("click context menu viewShelf: %v", err)
		}
		if app.menuPkg != nil {
			t.Fatalf("expected context menu closed after click")
		}
		if app.sectionID != pkg.Section {
			t.Fatalf("expected sectionID=%q, got %q", pkg.Section, app.sectionID)
		}
	})

	t.Run("fish-code-block-toggle", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Settings view: narrow to fish so the panel is in viewport, then toggle fish.init.
		app.query = "fish"
		if err := tt.Click(app.t("nav.settings", nil)); err != nil {
			t.Fatalf("switch to settings: %v", err)
		}
		_, lineCount := dedentCode(app.snap.Programs.Fish.InteractiveShellInit)
		if lineCount > 0 {
			toggleLabel := app.t("card.lines", map[string]any{"n": lineCount})
			if err := tt.Click(toggleLabel); err != nil {
				t.Fatalf("click fish.init toggle %q: %v", toggleLabel, err)
			}
			if !app.fishCodeOpen {
				t.Fatalf("expected fishCodeOpen=true after toggle")
			}
			if !tt.HasText(app.t("card.copyCode", nil)) {
				t.Fatalf("expected copy script button once fish.init expanded")
			}
		}
	})
}

func TestIsSafeHomepageURL(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "https://example.com", want: true},
		{raw: "http://example.com", want: true},
		{raw: "HTTPS://EXAMPLE.COM/path?q=1#frag", want: true},
		{raw: "HTTP://localhost:8080/docs", want: true},
		{raw: "https://[::1]:8443/", want: true},
		{raw: "  https://example.com/trimmed  ", want: true},
		{raw: "", want: false},
		{raw: "   ", want: false},
		{raw: "file:///tmp/MARKER_NON_HTTP_URI", want: false},
		{raw: "file:///etc/passwd", want: false},
		{raw: "javascript:alert(1)", want: false},
		{raw: "ssh://git.example.com/repo", want: false},
		{raw: "ftp://example.com/file", want: false},
		{raw: "mailto:user@example.com", want: false},
		{raw: "data:text/html,hi", want: false},
		{raw: "example.com", want: false},
		{raw: "//example.com/path", want: false},
		{raw: "https:///path", want: false},
		{raw: "http://", want: false},
		{raw: "https://:8080/path", want: false},
		{raw: "http:example.com", want: false},
		{raw: "https://exa\nmple.com", want: false},
		{raw: "https://example.com/\x7f", want: false},
		{raw: "\x00https://example.com", want: false},
	}

	for _, tc := range tests {
		if got := isSafeHomepageURL(tc.raw); got != tc.want {
			t.Errorf("isSafeHomepageURL(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestHomepageURLSchemeRestriction(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	safeHTTPS := Package{
		Pname:       "safe-https-pkg",
		Description: strPtr("Safe HTTPS package"),
		Homepage:    strPtr("https://example.com"),
		Section:     "shell",
	}
	safeHTTP := Package{
		Pname:       "safe-http-pkg",
		Description: strPtr("Safe HTTP package"),
		Homepage:    strPtr("http://example.org"),
		Section:     "shell",
	}
	unsafePkgs := []Package{
		{
			Pname:       "marker-file-pkg",
			Description: strPtr("Unsafe file URI package"),
			Homepage:    strPtr("file:///tmp/MARKER_NON_HTTP_URI"),
			Section:     "shell",
		},
		{
			Pname:       "unsafe-js-pkg",
			Description: strPtr("Unsafe javascript URI package"),
			Homepage:    strPtr("javascript:alert(1)"),
			Section:     "shell",
		},
		{
			Pname:       "unsafe-ssh-pkg",
			Description: strPtr("Unsafe ssh URI package"),
			Homepage:    strPtr("ssh://git.example.com/repo"),
			Section:     "shell",
		},
		{
			Pname:       "unsafe-hostless-pkg",
			Description: strPtr("Unsafe hostless URI package"),
			Homepage:    strPtr("https:///missing-host"),
			Section:     "shell",
		},
	}

	items := append([]Package{safeHTTPS, safeHTTP}, unsafePkgs...)
	snapFixture := Snapshot{
		Meta: Meta{
			Hostname:     "test-host",
			System:       "x86_64-linux",
			PackageCount: len(items),
		},
		Total: len(items),
		Sections: []Section{
			{ID: "shell", Label: "Shell & CLI", Items: items},
		},
	}
	raw, err := json.Marshal(snapFixture)
	if err != nil {
		t.Fatalf("marshal fixture snapshot: %v", err)
	}
	snapshotPath := filepath.Join(t.TempDir(), "snapshot.json")
	if err := os.WriteFile(snapshotPath, raw, 0o644); err != nil {
		t.Fatalf("write fixture snapshot: %v", err)
	}

	t.Run("safe-links", func(t *testing.T) {
		app := mustTestAppFromSnapshot(t, snapshotPath)
		tt := newReducedMotionTester(app, 1280, 900)

		// Safe HTTPS and HTTP packages open cleanly from both detail sheet and context menu.
		for _, safe := range []Package{safeHTTPS, safeHTTP} {
			pkg := safe
			app.selectedPkg = &pkg
			app.sheetOpenAt = tt.Now()
			tt.Frame()
			if err := tt.Click(app.t("detail.openHomepage", nil)); err != nil {
				t.Fatalf("%s detail sheet click openHomepage: %v", pkg.Pname, err)
			}
			app.selectedPkg = nil

			app.menuPkg = &pkg
			app.menuOpenAt = tt.Now()
			app.menuX, app.menuY = 400, 300
			tt.Frame()
			if err := tt.Click(app.t("menu.openHomepage", nil)); err != nil {
				t.Fatalf("%s context menu click openHomepage: %v", pkg.Pname, err)
			}
			app.menuPkg = nil
		}

		opened := tt.OpenedURLs()
		if !slices.Contains(opened, "https://example.com") {
			t.Fatalf("expected https://example.com in OpenedURLs, got %v", opened)
		}
		if !slices.Contains(opened, "http://example.org") {
			t.Fatalf("expected http://example.org in OpenedURLs, got %v", opened)
		}
	})

	t.Run("unsafe-scheme-blocking", func(t *testing.T) {
		app := mustTestAppFromSnapshot(t, snapshotPath)
		tt := newReducedMotionTester(app, 1280, 900)

		// Unsafe schemes must not render Open homepage actions or dispatch to c.OpenURL.
		for _, unsafe := range unsafePkgs {
			pkg := unsafe
			hp := strVal(pkg.Homepage)

			app.selectedPkg = &pkg
			app.sheetOpenAt = tt.Now()
			tt.Frame()
			if !tt.HasText(hp) {
				t.Errorf("%s detail sheet should still display raw homepage metadata text %q", pkg.Pname, hp)
			}
			if err := tt.Click(app.t("detail.openHomepage", nil)); err == nil {
				t.Errorf("%s detail sheet unexpectedly rendered clickable openHomepage for %q", pkg.Pname, hp)
			}
			app.selectedPkg = nil

			app.menuPkg = &pkg
			app.menuOpenAt = tt.Now()
			app.menuX, app.menuY = 400, 300
			tt.Frame()
			if err := tt.Click(app.t("menu.openHomepage", nil)); err == nil {
				t.Errorf("%s context menu unexpectedly rendered clickable openHomepage for %q", pkg.Pname, hp)
			}
			app.menuPkg = nil
		}

		opened := tt.OpenedURLs()
		for _, unsafe := range unsafePkgs {
			hp := strVal(unsafe.Homepage)
			if slices.Contains(opened, hp) {
				t.Fatalf("unsafe URL %q must never appear in OpenedURLs, got %v", hp, opened)
			}
		}
	})

	t.Run("direct-sink", func(t *testing.T) {
		app := mustTestAppFromSnapshot(t, snapshotPath)

		// Direct calls to openURLAndFlash with unsafe URLs must also be blocked at the sink.
		sinkTester := ui.NewTesterWith(func(c *ui.Context) {
			app.openURLAndFlash(c, "file:///tmp/MARKER_NON_HTTP_URI")
			app.openURLAndFlash(c, "javascript:alert(1)")
			app.openURLAndFlash(c, "https:///missing-host")
			app.openURLAndFlash(c, "  https://example.com/direct  ")
		}, 400, 200, ui.TesterOptions{
			Preferences: ui.Preferences{ReduceMotion: true},
		})
		sinkOpened := sinkTester.OpenedURLs()
		if !slices.Equal(sinkOpened, []string{"https://example.com/direct"}) {
			t.Fatalf("direct sink test OpenedURLs = %v, want [https://example.com/direct]", sinkOpened)
		}
	})
}

func TestCacheInvalidation(t *testing.T) {
	t.Run("theme-cache", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Theme cache reuses *ui.Theme on unchanged mode and invalidates on dark/light change.
		app.themeMode = ThemeLight
		tt.Frame()
		lightTheme := app.cachedTheme
		if lightTheme == nil || app.cachedThemeDark {
			t.Fatalf("expected cached light theme, got theme=%v dark=%v", lightTheme, app.cachedThemeDark)
		}
		tt.Frame()
		if app.cachedTheme != lightTheme {
			t.Fatalf("expected *ui.Theme to be reused across frames with unchanged dark mode")
		}
		app.themeMode = ThemeDark
		tt.Frame()
		if app.cachedTheme == lightTheme || !app.cachedThemeDark {
			t.Fatalf("expected *ui.Theme to rebuild when switching to ThemeDark")
		}
		darkTheme := app.cachedTheme
		tt.Frame()
		if app.cachedTheme != darkTheme {
			t.Fatalf("expected dark *ui.Theme to be reused across frames")
		}
	})

	t.Run("filtered-sections", func(t *testing.T) {
		app := mustTestApp(t)

		// Overview filteredSections cache invalidates on query, sectionID, localOnly, locale, snap, and auto-translations.
		_, allCount := app.filteredSections()
		if allCount != app.snap.Total {
			t.Fatalf("expected %d packages, got %d", app.snap.Total, allCount)
		}

		app.query = "zzzz-no-match"
		if _, n := app.filteredSections(); n != 0 {
			t.Fatalf("expected 0 matches after query change, got %d", n)
		}
		app.query = ""
		if _, n := app.filteredSections(); n != allCount {
			t.Fatalf("expected %d after clearing query, got %d", allCount, n)
		}

		app.sectionID = app.snap.Sections[0].ID
		if _, n := app.filteredSections(); n != len(app.snap.Sections[0].Items) {
			t.Fatalf("expected %d in section %q, got %d", len(app.snap.Sections[0].Items), app.sectionID, n)
		}
		app.sectionID = ""

		app.localOnly = true
		if _, n := app.filteredSections(); n != app.snap.Meta.LocalCount {
			t.Fatalf("expected %d local packages, got %d", app.snap.Meta.LocalCount, n)
		}
		app.localOnly = false

		// Locale switch invalidates package index & search haystacks.
		app.query = "文件管理器"
		_, zhHits := app.filteredSections()
		if zhHits == 0 {
			t.Fatalf("expected zh search hits for '文件管理器'")
		}
		app.setLocale("en")
		if _, enHits := app.filteredSections(); enHits != 0 {
			t.Fatalf("expected 0 en hits for Chinese description query, got %d", enHits)
		}
		app.setLocale("zh")
		app.query = ""

		// Snapshot pointer replacement + auto-translation invalidation.
		enDesc := "Unique synthetic package for cache test"
		newSnap := *app.snap
		newSnap.Sections = append([]Section(nil), app.snap.Sections...)
		newSnap.Sections[0] = Section{
			ID:    app.snap.Sections[0].ID,
			Label: app.snap.Sections[0].Label,
			Items: append([]Package{{
				Pname:       "cache-synth-pkg",
				Description: &enDesc,
				Section:     app.snap.Sections[0].ID,
			}}, app.snap.Sections[0].Items...),
		}
		newSnap.Total = app.snap.Total + 1
		app.snap = &newSnap

		if _, n := app.filteredSections(); n != newSnap.Total {
			t.Fatalf("expected filteredSections to reflect new snap total %d, got %d", newSnap.Total, n)
		}

		app.query = "缓存失效测试工具"
		if _, n := app.filteredSections(); n != 0 {
			t.Fatalf("expected 0 hits before auto-translation, got %d", n)
		}
		app.tr.SetAutoDescription("zh", "cache-synth-pkg", enDesc, "用于缓存失效测试工具")
		if _, n := app.filteredSections(); n != 1 {
			t.Fatalf("expected 1 hit after SetAutoDescription invalidated cache, got %d", n)
		}
	})

	t.Run("filtered-settings-panels", func(t *testing.T) {
		app := mustTestApp(t)

		// Settings cache invalidates on snap, sectionID, query, and locale, while preserving raw values for copy.
		nixStoreVal := "/nix/store/0123456789abcdefghijklmnopqrstuv-demo-tool-1.2/bin/demo"
		newSnap := *app.snap
		newSnap.Core.Kernel = nixStoreVal
		newSnap.Programs.Zoxide.Options = []string{nixStoreVal}
		app.snap = &newSnap
		app.viewMode = viewSettings

		panels := app.filteredSettingsPanels()
		var foundScalar, foundTag bool
		for _, pan := range panels {
			for _, r := range pan.Rows {
				if r.Key == "core.kernel" {
					foundScalar = true
					if r.scalarRaw != nixStoreVal || r.scalarText != "demo-tool-1.2/bin/demo" {
						t.Fatalf("core.kernel precomputed mismatch: raw=%q text=%q", r.scalarRaw, r.scalarText)
					}
				}
				if r.Key == "zoxide.options" {
					foundTag = true
					if len(r.tags) != 1 || r.tags[0].raw != nixStoreVal || r.tags[0].pretty != "demo-tool-1.2/bin/demo" {
						t.Fatalf("zoxide.options precomputed tags mismatch: %+v", r.tags)
					}
				}
			}
		}
		if !foundScalar || !foundTag {
			t.Fatalf("expected updated snap settings rows to be present: scalar=%v tag=%v", foundScalar, foundTag)
		}

		app.sectionID = "gaming"
		if got := len(app.filteredSettingsPanels()); got != 1 {
			t.Fatalf("expected 1 gaming settings panel, got %d", got)
		}
		app.sectionID = ""

		app.query = "demo-tool-1.2"
		if got := len(app.filteredSettingsPanels()); got != 2 {
			t.Fatalf("expected 2 panels matching 'demo-tool-1.2' (core & zoxide), got %d", got)
		}

		// Locale switch invalidates settings panel cache (localized labels & haystacks).
		app.query = "系统与启动"
		if got := len(app.filteredSettingsPanels()); got == 0 {
			t.Fatalf("expected zh settings title match for '系统与启动'")
		}
		app.setLocale("en")
		if got := len(app.filteredSettingsPanels()); got != 0 {
			t.Fatalf("expected 0 en settings matches for Chinese title '系统与启动', got %d", got)
		}
	})
}

func TestResolveRepoRoot(t *testing.T) {
	writeDataNix := func(t *testing.T, root string) {
		t.Helper()
		p := filepath.Join(root, "pkgs", "overview", "data.nix")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", p, err)
		}
		if err := os.WriteFile(p, []byte("{}\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", p, err)
		}
	}

	origWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(origWD)
	})

	base := t.TempDir()
	trustedDir := filepath.Join(base, "trusted")
	untrustedDir := filepath.Join(base, "untrusted")
	untrustedSubDir := filepath.Join(untrustedDir, "a", "b")
	explicitDir := filepath.Join(base, "explicit")
	homeDir := filepath.Join(base, "home")
	homeDotfiles := filepath.Join(homeDir, "dotfiles")

	writeDataNix(t, trustedDir)
	writeDataNix(t, untrustedDir)
	writeDataNix(t, explicitDir)
	writeDataNix(t, homeDotfiles)
	if err := os.MkdirAll(untrustedSubDir, 0o755); err != nil {
		t.Fatalf("mkdir untrusted subdir: %v", err)
	}
	t.Setenv("HOME", homeDir)

	// Untrusted cwd must not override built-in repoRoot.
	if err := os.Chdir(untrustedDir); err != nil {
		t.Fatalf("chdir untrusted: %v", err)
	}
	if got := resolveRepoRoot("", trustedDir); got != trustedDir {
		t.Fatalf("cwd=%s: resolveRepoRoot(\"\", %q) = %q, want %q", untrustedDir, trustedDir, got, trustedDir)
	}

	// Untrusted cwd/../.. must not override built-in repoRoot.
	if err := os.Chdir(untrustedSubDir); err != nil {
		t.Fatalf("chdir untrusted subdir: %v", err)
	}
	if got := resolveRepoRoot("", trustedDir); got != trustedDir {
		t.Fatalf("cwd=%s: resolveRepoRoot(\"\", %q) = %q, want %q", untrustedSubDir, trustedDir, got, trustedDir)
	}

	// Explicit --repo still overrides built-in repoRoot.
	if got := resolveRepoRoot(explicitDir, trustedDir); got != explicitDir {
		t.Fatalf("resolveRepoRoot(%q, %q) = %q, want %q", explicitDir, trustedDir, got, explicitDir)
	}

	// Without explicit or built-in, fall back to $HOME/dotfiles rather than cwd.
	if got := resolveRepoRoot("", ""); got != homeDotfiles {
		t.Fatalf("resolveRepoRoot(\"\", \"\") = %q, want %q", got, homeDotfiles)
	}

	// If no candidate has pkgs/overview/data.nix, return builtIn.
	emptyHome := filepath.Join(base, "empty-home")
	if err := os.MkdirAll(emptyHome, 0o755); err != nil {
		t.Fatalf("mkdir empty-home: %v", err)
	}
	t.Setenv("HOME", emptyHome)
	missingBuiltIn := filepath.Join(base, "missing-builtin")
	if got := resolveRepoRoot("", missingBuiltIn); got != missingBuiltIn {
		t.Fatalf("resolveRepoRoot(\"\", %q) = %q, want %q", missingBuiltIn, got, missingBuiltIn)
	}
}

func TestEvalFlakeSnapshotCachePermissions(t *testing.T) {
	base := t.TempDir()
	repoDir := filepath.Join(base, "repo")
	dataNix := filepath.Join(repoDir, "pkgs", "overview", "data.nix")
	if err := os.MkdirAll(filepath.Dir(dataNix), 0o755); err != nil {
		t.Fatalf("mkdir data.nix parent: %v", err)
	}
	if err := os.WriteFile(dataNix, []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write data.nix: %v", err)
	}

	snapPath := filepath.Join(base, "fixture-snapshot.json")
	if err := os.WriteFile(snapPath, embeddedSnapshot, 0o600); err != nil {
		t.Fatalf("write fixture snapshot: %v", err)
	}

	fakeBin := filepath.Join(base, "bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatalf("mkdir fake bin: %v", err)
	}
	fakeNix := filepath.Join(fakeBin, "nix")
	script := fmt.Sprintf("#!/bin/sh\ncat %q\n", snapPath)
	if err := os.WriteFile(fakeNix, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake nix: %v", err)
	}

	cacheHome := filepath.Join(base, "cache")
	t.Setenv("XDG_CACHE_HOME", cacheHome)
	t.Setenv("PATH", fakeBin+string(os.PathListSeparator)+os.Getenv("PATH"))

	snap, err := evalFlakeSnapshot(context.Background(), repoDir)
	if err != nil {
		t.Fatalf("evalFlakeSnapshot: %v", err)
	}
	if snap == nil || snap.Meta.Hostname == "" {
		t.Fatalf("expected valid snapshot, got %+v", snap)
	}

	cacheDir := filepath.Join(cacheHome, "overview")
	cacheFile := filepath.Join(cacheDir, "snapshot.json")

	dirInfo, err := os.Stat(cacheDir)
	if err != nil {
		t.Fatalf("stat cache dir: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("cache dir mode = %04o, want 0700", got)
	}

	fileInfo, err := os.Stat(cacheFile)
	if err != nil {
		t.Fatalf("stat cache file: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("cache file mode = %04o, want 0600", got)
	}

	// Pre-existing looser permissions must be tightened on subsequent refresh.
	if err := os.Chmod(cacheDir, 0o755); err != nil {
		t.Fatalf("chmod cache dir: %v", err)
	}
	if err := os.Chmod(cacheFile, 0o644); err != nil {
		t.Fatalf("chmod cache file: %v", err)
	}
	if _, err := evalFlakeSnapshot(context.Background(), repoDir); err != nil {
		t.Fatalf("second evalFlakeSnapshot: %v", err)
	}
	dirInfo, err = os.Stat(cacheDir)
	if err != nil {
		t.Fatalf("stat cache dir after refresh: %v", err)
	}
	if got := dirInfo.Mode().Perm(); got != 0o700 {
		t.Fatalf("cache dir mode after refresh = %04o, want 0700", got)
	}
	fileInfo, err = os.Stat(cacheFile)
	if err != nil {
		t.Fatalf("stat cache file after refresh: %v", err)
	}
	if got := fileInfo.Mode().Perm(); got != 0o600 {
		t.Fatalf("cache file mode after refresh = %04o, want 0600", got)
	}
}

func TestSearchByProvidedPrograms(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	const fullRev = "23bf3288d87fd6d46b0f2ef6e7050b770839f5d6"

	items := []Package{
		{
			Pname:       "ripgrep",
			Version:     strPtr("16.0.0"),
			Description: strPtr("Utility that combines the usability of The Silver Searcher with the raw speed of grep"),
			Section:     "shell",
			MainProgram: strPtr("rg"),
			Programs:    []string{"rg"},
			Position:    strPtr("pkgs/by-name/ri/ripgrep/package.nix:45"),
		},
		{
			Pname:       "helix-wrapped-25.07.1",
			Description: strPtr("A post-modern modal text editor"),
			Section:     "dev",
			MainProgram: strPtr("hx"),
			Programs:    []string{"hx"},
			Position:    strPtr("pkgs/by-name/he/helix/package.nix:60"),
		},
		{
			Pname:       "jujutsu",
			Version:     strPtr("0.48.0"),
			Description: strPtr("Git-compatible DVCS that is both simple and powerful"),
			Section:     "dev",
			MainProgram: strPtr("jj"),
			Programs:    []string{"jj"},
			Position:    strPtr("pkgs/by-name/ju/jujutsu/package.nix:55"),
		},
		{
			Pname:       "bind",
			Version:     strPtr("9.20.31"),
			Description: strPtr("Domain name server"),
			Section:     "network",
			MainProgram: strPtr("dig"),
			Programs:    []string{"delv", "dig", "host", "mdig", "named", "nslookup", "nsupdate", "rndc"},
			Position:    strPtr("pkgs/servers/dns/bind/default.nix:142"),
		},
		{
			Pname:       "android-tools",
			Version:     strPtr("37.0.0p1"),
			Description: strPtr("Android SDK platform tools"),
			Section:     "dev",
			MainProgram: strPtr("adb"),
			Programs:    []string{"adb", "fastboot", "mke2fs.android"},
			Position:    strPtr("pkgs/by-name/an/android-tools/package.nix:88"),
		},
		{
			Pname:       "wl-clipboard",
			Version:     strPtr("2.3.0"),
			Description: strPtr("Command-line copy/paste utilities for Wayland"),
			Section:     "desktop",
			MainProgram: strPtr("wl-copy"),
			Programs:    []string{"wl-copy", "wl-paste"},
			Position:    strPtr("pkgs/by-name/wl/wl-clipboard/package.nix:31"),
		},
	}

	app := mustTestApp(t)
	app.setLocale("en")
	app.snap = &Snapshot{
		Meta: Meta{
			Hostname:       "nixos",
			System:         "x86_64-linux",
			NixpkgsRev:     fullRev[:7],
			NixpkgsFullRev: fullRev,
			PackageCount:   len(items),
		},
		Total: len(items),
		Sections: []Section{
			{ID: "shell", Label: "Shell & CLI", Items: []Package{items[0]}},
			{ID: "dev", Label: "Development", Items: []Package{items[1], items[2], items[4]}},
			{ID: "network", Label: "Network", Items: []Package{items[3]}},
			{ID: "desktop", Label: "Desktop", Items: []Package{items[5]}},
		},
	}

	cases := []struct {
		query string
		want  string
	}{
		{"rg", "ripgrep"},
		{"hx", "helix-wrapped-25.07.1"},
		{"jj", "jujutsu"},
		{"dig", "bind"},
		{"adb", "android-tools"},
		{"wl-copy", "wl-clipboard"},
		{"wl-paste", "wl-clipboard"},
		{"fastboot android", "android-tools"},
		{"DIG network", "bind"},
	}

	for _, tc := range cases {
		app.query = tc.query
		secs, _ := app.filteredSections()
		var got []string
		for _, sec := range secs {
			for _, p := range sec.Items {
				got = append(got, p.Pname)
				if !app.matchesPkg(p) {
					t.Errorf("query %q: matchesPkg(%q) = false, want true", tc.query, p.Pname)
				}
			}
		}
		if !slices.Contains(got, tc.want) {
			t.Errorf("query %q: filteredSections returned %v, want %q", tc.query, got, tc.want)
		}
	}

	// Backward compatibility: older snapshots lacking new fields still parse cleanly.
	legacyJSON := `{"meta":{"hostname":"old-host","nixpkgsRev":"a349d4b"},"sections":[{"id":"shell","label":"Shell","items":[{"pname":"ripgrep","section":"shell"}]}],"total":1}`
	legacySnap, err := parseSnapshot([]byte(legacyJSON))
	if err != nil {
		t.Fatalf("parseSnapshot legacy JSON: %v", err)
	}
	if legacySnap.Meta.NixpkgsFullRev != "" {
		t.Fatalf("expected empty NixpkgsFullRev on legacy snapshot, got %q", legacySnap.Meta.NixpkgsFullRev)
	}
	pkg0 := legacySnap.Sections[0].Items[0]
	if pkg0.Position != nil || pkg0.MainProgram != nil || len(pkg0.Programs) != 0 {
		t.Fatalf("expected zero optional fields on legacy package, got %+v", pkg0)
	}
}

func TestSourceURLAndLocalPathResolution(t *testing.T) {
	const fullRev = "23bf3288d87fd6d46b0f2ef6e7050b770839f5d6"
	const shortRev = "23bf328"

	if got, want := upstreamSourceURL("pkgs/servers/dns/bind/default.nix:142", fullRev, shortRev),
		"https://github.com/NixOS/nixpkgs/blob/"+fullRev+"/pkgs/servers/dns/bind/default.nix#L142"; got != want {
		t.Fatalf("upstreamSourceURL fullRev = %q, want %q", got, want)
	}
	if got, want := upstreamSourceURL("pkgs/by-name/ri/ripgrep/package.nix:45", "", shortRev),
		"https://github.com/NixOS/nixpkgs/blob/"+shortRev+"/pkgs/by-name/ri/ripgrep/package.nix#L45"; got != want {
		t.Fatalf("upstreamSourceURL shortRev fallback = %q, want %q", got, want)
	}
	if got, want := upstreamSourceURL("pkgs/by-name/ri/ripgrep/package.nix", fullRev, shortRev),
		"https://github.com/NixOS/nixpkgs/blob/"+fullRev+"/pkgs/by-name/ri/ripgrep/package.nix"; got != want {
		t.Fatalf("upstreamSourceURL without line = %q, want %q", got, want)
	}
	for _, bad := range []string{
		"",
		"/etc/passwd:1",
		"../outside.nix:10",
		"pkgs/../../etc/passwd:1",
		"pkgs/bad\nline.nix:1",
	} {
		if got := upstreamSourceURL(bad, fullRev, shortRev); got != "" {
			t.Errorf("upstreamSourceURL(%q) = %q, want empty", bad, got)
		}
	}
	if got := upstreamSourceURL("pkgs/servers/dns/bind/default.nix:142", "unknown", "unknown"); got != "" {
		t.Errorf("upstreamSourceURL with unknown rev = %q, want empty", got)
	}

	repoDir := filepath.Join(t.TempDir(), "dotfiles")
	absPath, ok := localSourcePath(repoDir, "pkgs/overview.nix:12")
	wantAbs := filepath.Join(repoDir, "pkgs", "overview.nix")
	if !ok || absPath != wantAbs {
		t.Fatalf("localSourcePath = (%q, %v), want (%q, true)", absPath, ok, wantAbs)
	}
	if _, ok := localSourcePath("", "pkgs/overview.nix:12"); ok {
		t.Fatalf("localSourcePath with empty repoRoot should return false")
	}
	if _, ok := localSourcePath(repoDir, "../escape.nix:1"); ok {
		t.Fatalf("localSourcePath with path traversal should return false")
	}
}

func TestDetailSheetProgramsAndSourceLinks(t *testing.T) {
	strPtr := func(s string) *string { return &s }
	const fullRev = "23bf3288d87fd6d46b0f2ef6e7050b770839f5d6"

	bindPkg := Package{
		Pname:       "bind",
		Version:     strPtr("9.20.31"),
		Description: strPtr("Domain name server"),
		Homepage:    strPtr("https://www.isc.org/bind/"),
		License:     []string{"mpl20"},
		Section:     "network",
		Module:      strPtr("modules/network/base.nix"),
		Position:    strPtr("pkgs/servers/dns/bind/default.nix:142"),
		MainProgram: strPtr("dig"),
		Programs: []string{
			"arpaname", "delv", "dig", "dnssec-keygen", "host",
			"mdig", "named", "nslookup", "nsupdate", "rndc", "tsig-keygen",
		},
	}
	localPkg := Package{
		Pname:       "overview",
		Version:     strPtr("0.1.0"),
		Description: strPtr("Native MyGo desktop app"),
		Local:       true,
		Section:     "desktop",
		Module:      strPtr("modules/desktop/apps.nix"),
		Position:    strPtr("pkgs/overview.nix:12"),
		MainProgram: strPtr("overview"),
		Programs:    []string{"overview"},
	}

	makeApp := func(repoRoot, locale string) *OverviewApp {
		app := mustTestApp(t)
		app.repoRoot = repoRoot
		app.setLocale(locale)
		app.snap = &Snapshot{
			Meta: Meta{
				Hostname:       "nixos",
				System:         "x86_64-linux",
				NixpkgsRev:     fullRev[:7],
				NixpkgsFullRev: fullRev,
				PackageCount:   2,
				LocalCount:     1,
			},
			Total: 2,
			Sections: []Section{
				{ID: "network", Label: "Network", Items: []Package{bindPkg}},
				{ID: "desktop", Label: "Desktop", Items: []Package{localPkg}},
			},
		}
		return app
	}

	t.Run("programs-chips-collapse-and-upstream-source", func(t *testing.T) {
		app := makeApp("", "en")
		tt := newReducedMotionTester(app, 1280, 900)

		pkg := bindPkg
		app.selectedPkg = &pkg
		app.sheetOpenAt = tt.Now()
		tt.Frame()

		// Main program chip "dig" is rendered and appears before secondary chips.
		digInfo, okDig := tt.Access("dig")
		arpanameInfo, okArp := tt.Access("arpaname")
		if !okDig || !okArp {
			t.Fatalf("expected dig (ok=%v) and arpaname (ok=%v) chips in detail sheet", okDig, okArp)
		}
		if digInfo.Bounds.X >= arpanameInfo.Bounds.X && digInfo.Bounds.Y <= arpanameInfo.Bounds.Y {
			t.Fatalf("expected mainProgram 'dig' before 'arpaname': dig=%+v arpaname=%+v", digInfo.Bounds, arpanameInfo.Bounds)
		}

		// Collapsed after 8 chips: 9th+ programs ("nsupdate", "rndc", "tsig-keygen") hidden until expanded.
		if _, ok := tt.Access("tsig-keygen"); ok {
			t.Fatalf("expected tsig-keygen to be hidden while collapsed")
		}
		moreLabel := app.t("detail.showMorePrograms", map[string]any{"count": 3})
		if !tt.HasText(moreLabel) {
			t.Fatalf("expected expand toggle %q", moreLabel)
		}

		// Clicking a chip copies the command name.
		if err := tt.Click("dig"); err != nil {
			t.Fatalf("click dig chip: %v", err)
		}
		if got := tt.Clipboard(); got != "dig" {
			t.Fatalf("clipboard after clicking dig chip = %q, want %q", got, "dig")
		}

		// Expanding reveals remaining programs and Show less toggle.
		if err := tt.Click(moreLabel); err != nil {
			t.Fatalf("click expand toggle %q: %v", moreLabel, err)
		}
		if !app.sheetProgramsExpanded {
			t.Fatalf("expected sheetProgramsExpanded=true")
		}
		if _, ok := tt.Access("tsig-keygen"); !ok {
			t.Fatalf("expected tsig-keygen chip visible after expanding")
		}
		if err := tt.Click("tsig-keygen"); err != nil {
			t.Fatalf("click tsig-keygen chip: %v", err)
		}
		if got := tt.Clipboard(); got != "tsig-keygen" {
			t.Fatalf("clipboard after clicking tsig-keygen = %q, want %q", got, "tsig-keygen")
		}

		// Clicking Source row link and Open source button both open pinned GitHub URL.
		wantURL := "https://github.com/NixOS/nixpkgs/blob/" + fullRev + "/pkgs/servers/dns/bind/default.nix#L142"
		if err := tt.Click("pkgs/servers/dns/bind/default.nix:142"); err != nil {
			t.Fatalf("click source row link: %v", err)
		}
		if !slices.Contains(tt.OpenedURLs(), wantURL) {
			t.Fatalf("after source row click OpenedURLs = %v, want %q", tt.OpenedURLs(), wantURL)
		}
		if err := tt.Click(app.t("detail.openSource", nil)); err != nil {
			t.Fatalf("click Open source button: %v", err)
		}
		if len(tt.OpenedURLs()) < 2 {
			t.Fatalf("expected Open source button to open URL again, got %v", tt.OpenedURLs())
		}

		// Verify no horizontal overflow and all interactive controls focusable.
		for _, a := range tt.AccessAll() {
			if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
				continue
			}
			if a.Bounds.X+a.Bounds.W > 1282 {
				t.Errorf("element %q overflows right edge: x=%.1f w=%.1f", a.Name, a.Bounds.X, a.Bounds.W)
			}
			if isInteractiveRole(a.Role) && !a.Focusable {
				t.Errorf("interactive element %q (role=%v) missing Focusable=true", a.Name, a.Role)
			}
		}

		// Context menu Open source action.
		app.selectedPkg = nil
		app.menuPkg = &pkg
		app.menuOpenAt = tt.Now()
		app.menuX, app.menuY = 400, 300
		tt.Frame()
		if err := tt.Click(app.t("menu.openSource", nil)); err != nil {
			t.Fatalf("click context menu openSource: %v", err)
		}
		if len(tt.OpenedURLs()) < 3 {
			t.Fatalf("expected context menu openSource to open %q, got %v", wantURL, tt.OpenedURLs())
		}
	})

	t.Run("local-source-open-and-copy-fallback", func(t *testing.T) {
		repoDir := filepath.Join(t.TempDir(), "dotfiles")
		app := makeApp(repoDir, "en")
		tt := newReducedMotionTester(app, 1280, 900)

		pkg := localPkg
		app.selectedPkg = &pkg
		app.sheetOpenAt = tt.Now()
		tt.Frame()

		if err := tt.Click(app.t("detail.openSource", nil)); err != nil {
			t.Fatalf("click local Open source: %v", err)
		}
		wantURI := "file://" + filepath.Join(repoDir, "pkgs", "overview.nix")
		if !slices.Contains(tt.OpenedURLs(), wantURI) {
			t.Fatalf("local Open source OpenedURLs = %v, want %q", tt.OpenedURLs(), wantURI)
		}

		// When repoRoot is empty, clicking Open source copies relative path:line.
		appNoRepo := makeApp("", "en")
		ttNoRepo := newReducedMotionTester(appNoRepo, 1280, 900)
		appNoRepo.selectedPkg = &pkg
		appNoRepo.sheetOpenAt = ttNoRepo.Now()
		ttNoRepo.Frame()
		if err := ttNoRepo.Click(appNoRepo.t("detail.openSource", nil)); err != nil {
			t.Fatalf("click local Open source without repoRoot: %v", err)
		}
		if got := ttNoRepo.Clipboard(); got != "pkgs/overview.nix:12" {
			t.Fatalf("clipboard fallback without repoRoot = %q, want %q", got, "pkgs/overview.nix:12")
		}
	})

	t.Run("localized-labels-en-and-zh", func(t *testing.T) {
		for _, loc := range []string{"en", "zh"} {
			app := makeApp("", loc)
			for _, key := range []string{
				"detail.programs",
				"detail.showMorePrograms",
				"detail.showLessPrograms",
				"detail.source",
				"detail.openSource",
				"menu.openSource",
			} {
				val := app.t(key, map[string]any{"count": 3})
				if val == "" || val == key || strings.Contains(val, "{count}") {
					t.Errorf("locale %s: bad translation for %q -> %q", loc, key, val)
				}
			}
		}
	})
}

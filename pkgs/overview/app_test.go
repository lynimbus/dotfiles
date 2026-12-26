package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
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

func TestRefreshErrorBannerIslandRecoveryAndAsyncNotices(t *testing.T) {
	t.Run("startup-failure-banner-dismiss-copy-and-retry", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		fullErr := "exit status 1: error: syntax error, unexpected ';'\n  at /etc/nixos/flake.nix:42:10\n  line 3 detail\n  line 4 detail"
		done := make(chan struct{}, 2)
		shouldFail := true
		updated := *app.snap
		updated.Meta.PackageCount = app.snap.Meta.PackageCount + 1

		app.refreshFunc = func(ctx context.Context) (*Snapshot, error) {
			if shouldFail {
				return nil, fmt.Errorf("%s", fullErr)
			}
			return &updated, nil
		}
		app.onRefreshDone = func() {
			done <- struct{}{}
		}

		// Silent startup refresh fails: inline banner appears, collapsed pill stays quiet (no notice),
		// but island exposes error state in its accessible label.
		app.triggerRefresh(nil, true)
		waitDone(t, done, 2*time.Second, "startup refresh failure")
		tt.Frame()

		if app.refreshErr != fullErr {
			t.Fatalf("expected refreshErr=%q, got %q", fullErr, app.refreshErr)
		}
		if app.island.noticeText != "" {
			t.Fatalf("silent startup failure should not flash collapsed pill, got noticeText=%q", app.island.noticeText)
		}
		if !tt.HasText(app.t("error.refreshTitle", nil)) {
			t.Fatalf("expected inline error banner title on startup failure")
		}
		if !tt.HasText(app.t("error.staleSnapshot", nil)) {
			t.Fatalf("expected stale snapshot note in inline error banner")
		}

		// Error state must not block browsing or switching to Settings; banner stays visible in Settings too.
		if err := tt.Click(app.t("nav.settings", nil)); err != nil {
			t.Fatalf("click settings tab while error active: %v", err)
		}
		if !tt.HasText(app.t("error.refreshTitle", nil)) {
			t.Fatalf("expected inline error banner visible in Settings view")
		}
		if err := tt.Click(app.t("nav.installed", nil)); err != nil {
			t.Fatalf("click installed tab while error active: %v", err)
		}

		// Copy error copies the full untruncated error text.
		if err := tt.Click(app.t("error.copy", nil)); err != nil {
			t.Fatalf("click banner copy error: %v", err)
		}
		if got := tt.Clipboard(); got != fullErr {
			t.Fatalf("clipboard = %q, want full error %q", got, fullErr)
		}
		// Let copy notice expire before checking island error label.
		tt.Advance(2500 * time.Millisecond)

		// Dismiss inline banner: banner hides while island retains error state.
		if err := tt.Click(app.t("error.dismiss", nil)); err != nil {
			t.Fatalf("click banner dismiss: %v", err)
		}
		if !app.refreshErrDismissed {
			t.Fatalf("expected refreshErrDismissed=true after clicking Dismiss")
		}
		if tt.HasText(app.t("error.refreshTitle", nil)) {
			t.Fatalf("expected inline error banner hidden after Dismiss")
		}

		// Expand Caramel Island via its error-state label and verify error details + retry.
		errIslandLabel := app.snap.Meta.Hostname + " status island — " + app.t("island.refreshFailed", nil)
		if err := tt.Click(errIslandLabel); err != nil {
			t.Fatalf("click island with error indicator %q: %v", errIslandLabel, err)
		}
		if !app.island.expanded {
			t.Fatalf("expected island expanded")
		}
		if !tt.HasText(app.t("island.refreshErrorTitle", nil)) {
			t.Fatalf("expected error title inside expanded Caramel Island")
		}
		if app.island.Height() <= 168 {
			t.Fatalf("expected expanded Caramel Island height > 168 when showing error, got %.1f", app.island.Height())
		}

		// Retry from expanded island succeeds and clears all error indicators.
		shouldFail = false
		if err := tt.Click(app.t("island.retryRefresh", nil)); err != nil {
			t.Fatalf("click island retry: %v", err)
		}
		waitDone(t, done, 2*time.Second, "retry refresh success")
		tt.Frame()

		if app.refreshErr != "" || app.refreshErrDismissed {
			t.Fatalf("expected refreshErr cleared after retry, got err=%q dismissed=%v", app.refreshErr, app.refreshErrDismissed)
		}
		if app.snap.Meta.PackageCount != updated.Meta.PackageCount {
			t.Fatalf("expected snapshot updated after retry, got count=%d", app.snap.Meta.PackageCount)
		}
		if tt.HasText(app.t("island.refreshErrorTitle", nil)) {
			t.Fatalf("expected island error card cleared after successful retry")
		}
	})

	t.Run("async-manual-refresh-queues-notice-resizes-and-auto-dismisses", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		gate := make(chan struct{})
		done := make(chan struct{}, 1)
		updated := *app.snap
		updated.Meta.PackageCount = app.snap.Meta.PackageCount + 2

		app.refreshFunc = func(ctx context.Context) (*Snapshot, error) {
			<-gate
			return &updated, nil
		}
		app.onRefreshDone = func() {
			done <- struct{}{}
		}

		// Trigger manual refresh via toolbar button.
		if err := tt.Click(app.t("toolbar.refresh", nil)); err != nil {
			t.Fatalf("click toolbar refresh: %v", err)
		}
		if !app.refreshing {
			t.Fatalf("expected app.refreshing=true while in flight")
		}

		// Open island while refreshing and verify busy label is shown.
		busyLabel := app.snap.Meta.Hostname + " status island — " + app.t("toolbar.refreshing", nil)
		if err := tt.Click(busyLabel); err != nil {
			t.Fatalf("click busy island: %v", err)
		}
		if !tt.HasText(app.t("toolbar.refreshing", nil)) {
			t.Fatalf("expected expanded island to display toolbar.refreshing while busy")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		// Move focus away from the collapsed island pill (Escape restores focus to it,
		// which intentionally pauses timed notices under WCAG 2.2 Technique G4).
		tt.ClickAt(20, 400)

		// Complete refresh and verify queued notice resizes pill and expires automatically.
		close(gate)
		waitDone(t, done, 2*time.Second, "manual refresh completion")
		tt.Frame()

		wantNotice := app.t("island.refreshDone", map[string]any{"count": updated.Meta.PackageCount})
		if app.island.noticeText != wantNotice {
			t.Fatalf("expected drained notice %q, got %q", wantNotice, app.island.noticeText)
		}
		if app.island.Width() < 190 {
			t.Fatalf("expected collapsed pill resized to fit notice, got width=%.1f", app.island.Width())
		}

		// Advance past 2200ms timeout without extra user input: notice clears automatically.
		tt.Advance(2600 * time.Millisecond)
		if app.island.noticeText != "" {
			t.Fatalf("expected refreshDone notice to auto-dismiss after timeout, got %q", app.island.noticeText)
		}
	})

	t.Run("error-banner-and-island-no-overflow-narrow-and-dark", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			w, h int
			dark ThemeMode
		}{
			{"narrow-light", 760, 900, ThemeLight},
			{"wide-dark", 1440, 960, ThemeDark},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := mustTestApp(t)
				app.themeMode = tc.dark
				app.refreshErr = "nix eval failed: attribute 'foo' missing in /etc/nixos/flake.nix"
				tt := newReducedMotionTester(app, tc.w, tc.h)

				if !tt.HasText(app.t("error.refreshTitle", nil)) {
					t.Fatalf("%s: missing inline error banner", tc.name)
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
	})
}

package main

import (
	"context"
	"fmt"
	"math"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func mustTestApp(t *testing.T) *OverviewApp {
	t.Helper()
	tr, err := loadI18n()
	if err != nil {
		t.Fatalf("loadI18n: %v", err)
	}
	snap, err := parseSnapshot(embeddedSnapshot)
	if err != nil {
		t.Fatalf("parseSnapshot: %v", err)
	}
	return newOverviewApp(snap, tr, "", time.Time{}, false, false)
}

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

func TestIconsDecodeWhenPresent(t *testing.T) {
	app := mustTestApp(t)
	checked := 0
	for _, sec := range app.snap.Sections {
		for _, pkg := range sec.Items {
			p := strVal(pkg.Icon)
			if p == "" {
				continue
			}
			if _, err := os.Stat(p); err != nil {
				continue // store path may not exist in an isolated sandbox
			}
			checked++
			if img := app.icons.Get(p); img == nil {
				t.Errorf("icon for %q failed to decode: %s", pkg.Pname, p)
			}
		}
	}
	t.Logf("decoded %d existing Nix store icons cleanly", checked)
}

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
			tt := ui.NewTesterWith(app.view, tc.w, tc.h, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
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
	app := mustTestApp(t)
	tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})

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

	// Empty search state.
	app.query = "zzzz-nothing-matches"
	tt.Frame()
	if !tt.HasText(app.t("empty.packages", nil)) {
		t.Fatalf("expected empty package message")
	}
	app.query = ""
	tt.Frame()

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
}

func TestDetailSheetAndCaramelIslandPhysics(t *testing.T) {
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

	// Expand Caramel Island and verify analytical 3-spring expansion settles cleanly.
	app.island = newCaramelIsland()
	tt.Frame()
	if err := tt.Click(app.snap.Meta.Hostname + " status island"); err != nil {
		t.Fatalf("click island: %v", err)
	}
	if !app.island.expanded {
		t.Fatalf("expected island to be expanded")
	}
	tt.Advance(1200 * time.Millisecond)
	if app.island.phase != islandStill {
		t.Fatalf("expected island expand spring to settle, phase=%v", app.island.phase)
	}
	if math.Abs(float64(app.island.Height()-168)) > 1.5 {
		t.Fatalf("expected expanded island height ~168, got %.2f", app.island.Height())
	}

	// Collapse via Escape and verify critical-damping shrink settles back to bean.
	tt.Key(0, ui.KeyEscape)
	tt.Advance(1200 * time.Millisecond)
	if app.island.expanded || app.island.phase != islandStill {
		t.Fatalf("expected island collapsed and settled, expanded=%v phase=%v", app.island.expanded, app.island.phase)
	}
	if math.Abs(float64(app.island.Height()-34)) > 1.5 {
		t.Fatalf("expected collapsed island height ~34, got %.2f", app.island.Height())
	}
}

func TestThemeContextMenuAndFishCodeBlock(t *testing.T) {
	app := mustTestApp(t)
	tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})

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

	// Settings view: narrow to fish so the panel is in viewport, then toggle fish.init.
	app.sectionID = ""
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
}

func TestCaramelPuddingMathInvariants(t *testing.T) {
	// Pudding release starts compressed, overshoots wide at t=0.28, tall at t=0.48, settles at 1.0.
	sx0, sy0 := evalPuddingRelease(0.92, 0.92, 0.85, 0)
	if math.Abs(float64(sx0-0.92)) > 1e-4 || math.Abs(float64(sy0-0.92)) > 1e-4 {
		t.Errorf("t=0 mismatch: %.3f, %.3f", sx0, sy0)
	}
	sx1, sy1 := evalPuddingRelease(0.92, 0.92, 0.85, 0.28)
	if sx1 <= 1.05 || sy1 >= 0.95 {
		t.Errorf("t=0.28 expected horizontal squash (sx>1.05, sy<0.95), got %.3f, %.3f", sx1, sy1)
	}
	sx2, sy2 := evalPuddingRelease(0.92, 0.92, 0.85, 0.48)
	if sx2 >= 0.98 || sy2 <= 1.03 {
		t.Errorf("t=0.48 expected vertical stretch (sx<0.98, sy>1.03), got %.3f, %.3f", sx2, sy2)
	}
	sxEnd, syEnd := evalPuddingRelease(0.92, 0.92, 0.85, 1.0)
	if sxEnd != 1 || syEnd != 1 {
		t.Errorf("t=1.0 expected (1, 1), got %.3f, %.3f", sxEnd, syEnd)
	}

	// Critically damped shrink spring must not overshoot below goal.
	x, v := 168.0, 0.0
	for i := 0; i < 60; i++ {
		x, v = springStep(x, v, 34.0, 1200.0, 1.0, 1.0/60.0)
		if x < 33.99 {
			t.Fatalf("critically damped spring overshot below goal: %.4f", x)
		}
	}
	if math.Abs(x-34.0) > 0.05 {
		t.Fatalf("critically damped spring failed to converge: %.4f", x)
	}

	// Reduced-motion mode must snap CaramelIsland immediately with zero spring motion.
	isl := newCaramelIsland()
	target := islandShape{W: 360, H: 168, R: 22}
	isl.To(target, true, true, time.Now())
	if isl.phase != islandStill || isl.Height() != 168 || isl.Width() != 360 {
		t.Fatalf("ReduceMotion island did not snap immediately: phase=%v w=%.1f h=%.1f",
			isl.phase, isl.Width(), isl.Height())
	}
}

func TestSilentStartupRefresh(t *testing.T) {
	app := mustTestApp(t)
	done := make(chan struct{}, 1)
	updated := *app.snap
	updated.Meta.PackageCount = app.snap.Meta.PackageCount + 1

	app.refreshFunc = func(ctx context.Context) (*Snapshot, error) {
		return &updated, nil
	}
	app.onRefreshDone = func() {
		done <- struct{}{}
	}
	app.triggerRefresh(nil, true)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("background refresh did not finish")
	}
	if !app.snapshotLive || app.snap.Meta.PackageCount != updated.Meta.PackageCount {
		t.Fatalf("expected silent background refresh to update snapshot, live=%v count=%d",
			app.snapshotLive, app.snap.Meta.PackageCount)
	}
}

func TestAutoTranslateDescriptionsAndCache(t *testing.T) {
	app := mustTestApp(t)
	enDesc := "Synthetic CLI tool for testing"
	pkg := Package{
		Pname:       "synthetic-auto-pkg",
		Description: &enDesc,
		Section:     "shell",
	}
	app.snap = &Snapshot{
		Meta: app.snap.Meta,
		Sections: []Section{
			{ID: "shell", Label: "Shell & CLI", Items: []Package{pkg}},
		},
	}

	// Before translation, zh falls back to upstream English description.
	if got := app.describe(pkg); got != enDesc {
		t.Fatalf("expected English fallback %q, got %q", enDesc, got)
	}

	done := make(chan struct{}, 1)
	app.translateFunc = func(ctx context.Context, text string) (string, error) {
		return "用于测试的命令行工具", nil
	}
	app.onTranslateDone = func() {
		done <- struct{}{}
	}
	app.triggerTranslateMissing()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("background translation did not finish")
	}

	if got := app.describe(pkg); got != "用于测试的命令行工具" {
		t.Fatalf("expected auto-translated description, got %q", got)
	}

	// Changing upstream description invalidates the stale auto-translation.
	enDesc2 := "Updated synthetic CLI tool"
	pkg.Description = &enDesc2
	if got := app.describe(pkg); got != enDesc2 {
		t.Fatalf("expected stale cache invalidated to %q, got %q", enDesc2, got)
	}

	// Cache round-trip.
	cacheFile := t.TempDir() + "/translations-zh.json"
	if err := saveTranslationCache(cacheFile, app.tr.SnapshotAutoDescriptions("zh")); err != nil {
		t.Fatalf("saveTranslationCache: %v", err)
	}
	tr2, err := loadI18n()
	if err != nil {
		t.Fatalf("loadI18n: %v", err)
	}
	tr2.LoadAutoDescriptions("zh", cacheFile)
	origPkg := Package{Pname: "synthetic-auto-pkg", Description: &enDesc, Section: "shell"}
	if got := tr2.Describe("zh", origPkg); got != "用于测试的命令行工具" {
		t.Fatalf("expected cached translation after reload, got %q", got)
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

func TestCacheInvalidation(t *testing.T) {
	app := mustTestApp(t)
	tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	// 1. Theme cache reuses *ui.Theme on unchanged mode and invalidates on dark/light change.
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

	// 2. Overview filteredSections cache invalidates on query, sectionID, localOnly, locale, snap, and auto-translations.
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
	nixStoreVal := "/nix/store/0123456789abcdefghijklmnopqrstuv-demo-tool-1.2/bin/demo"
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
	newSnap.Core.Kernel = nixStoreVal
	newSnap.Programs.Zoxide.Options = []string{nixStoreVal}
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
	app.query = ""

	// 3. Settings cache invalidates on snap, sectionID, query, and locale, while preserving raw values for copy.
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
}

func mustBenchApp(b *testing.B) *OverviewApp {
	b.Helper()
	tr, err := loadI18n()
	if err != nil {
		b.Fatalf("loadI18n: %v", err)
	}
	snap, err := parseSnapshot(embeddedSnapshot)
	if err != nil {
		b.Fatalf("parseSnapshot: %v", err)
	}
	return newOverviewApp(snap, tr, "", time.Time{}, false, false)
}

func BenchmarkFilteredSections(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "editor"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustBenchApp(b)
			app.query = tc.query
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_, _ = app.filteredSections()
			}
		})
	}
}

func BenchmarkFilteredSettingsPanels(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "fish"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustBenchApp(b)
			app.viewMode = viewSettings
			app.query = tc.query
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				_ = app.filteredSettingsPanels()
			}
		})
	}
}

func BenchmarkFrameOverview(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "editor"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustBenchApp(b)
			app.query = tc.query
			tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			tt.Frame()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
		})
	}
}

func BenchmarkFrameSettings(b *testing.B) {
	for _, tc := range []struct {
		name  string
		query string
	}{
		{"all", ""},
		{"search", "fish"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			app := mustBenchApp(b)
			app.viewMode = viewSettings
			app.query = tc.query
			tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})
			tt.Frame()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				tt.Frame()
			}
		})
	}
}


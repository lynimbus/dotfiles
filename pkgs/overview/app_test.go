package main

import (
	"context"
	"errors"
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

func assertNoSkippedHeadingLevels(t *testing.T, label string, headings []ui.AccessInfo) {
	t.Helper()
	if len(headings) == 0 {
		t.Fatalf("%s: expected at least one RoleHeading node", label)
	}
	if headings[0].Level != 1 {
		t.Errorf("%s: first heading %q has level %d, want 1", label, headings[0].Name, headings[0].Level)
	}
	for i := 1; i < len(headings); i++ {
		prev, curr := headings[i-1], headings[i]
		if curr.Level < 1 || curr.Level > 6 {
			t.Errorf("%s: heading %q has invalid level %d", label, curr.Name, curr.Level)
		}
		if curr.Level > prev.Level+1 {
			t.Errorf("%s: skipped heading level from H%d (%q) to H%d (%q)",
				label, prev.Level, prev.Name, curr.Level, curr.Name)
		}
	}
}

func TestAccessibilityHeadingsAndLandmarks(t *testing.T) {
	for _, vp := range []struct {
		name string
		w, h int
	}{
		{"wide-1280", 1280, 900},
		{"narrow-720", 720, 900},
	} {
		t.Run(vp.name, func(t *testing.T) {
			app := mustTestApp(t)
			tt := ui.NewTesterWith(app.view, vp.w, vp.h, ui.TesterOptions{
				Preferences: ui.Preferences{ReduceMotion: true},
			})

			checkLandmarks := func(viewName string) []ui.AccessInfo {
				all := tt.AccessAll()
				counts := map[ui.Role]int{}
				var navLabels []string
				for _, n := range all {
					counts[n.Role]++
					if n.Role == ui.RoleNavigation {
						navLabels = append(navLabels, n.Name)
					}
				}
				for _, role := range []ui.Role{ui.RoleNavigation, ui.RoleMain, ui.RoleSearch, ui.RoleContentInfo, ui.RoleRegion, ui.RoleStatus} {
					if counts[role] < 1 {
						t.Errorf("%s/%s: expected at least 1 node with role %v, got 0", vp.name, viewName, role)
					}
				}
				if len(navLabels) == 0 || navLabels[0] == "" {
					t.Errorf("%s/%s: expected RoleNavigation landmark to have a localized label", vp.name, viewName)
				}
				return all
			}

			// Packages view: H1 page title + H2 section titles, no skipped levels.
			pkgNodes := checkLandmarks("packages")
			var pkgHeadings []ui.AccessInfo
			pkgLevels := map[int]int{}
			for _, n := range pkgNodes {
				if n.Role == ui.RoleHeading {
					pkgHeadings = append(pkgHeadings, n)
					pkgLevels[n.Level]++
				}
			}
			assertNoSkippedHeadingLevels(t, vp.name+"/packages", pkgHeadings)
			if pkgLevels[1] != 1 {
				t.Errorf("%s/packages: expected 1 H1 heading, got %d", vp.name, pkgLevels[1])
			}
			if pkgLevels[2] < 1 {
				t.Errorf("%s/packages: expected >= 1 H2 section headings, got %d", vp.name, pkgLevels[2])
			}

			// Settings view: H1 page title + H2 scenario titles + H3 panel titles, no skipped levels.
			app.viewMode = viewSettings
			tt.Frame()
			setNodes := checkLandmarks("settings")
			var setHeadings []ui.AccessInfo
			setLevels := map[int]int{}
			for _, n := range setNodes {
				if n.Role == ui.RoleHeading {
					setHeadings = append(setHeadings, n)
					setLevels[n.Level]++
				}
			}
			assertNoSkippedHeadingLevels(t, vp.name+"/settings", setHeadings)
			if setLevels[1] != 1 {
				t.Errorf("%s/settings: expected 1 H1 heading, got %d", vp.name, setLevels[1])
			}
			if setLevels[2] < 1 {
				t.Errorf("%s/settings: expected >= 1 H2 scenario headings, got %d", vp.name, setLevels[2])
			}
			if setLevels[3] < 14 {
				t.Errorf("%s/settings: expected >= 14 H3 panel headings, got %d", vp.name, setLevels[3])
			}
		})
	}

	// Detail Sheet modal exposes RoleDialog and an H2 heading for pkg.Pname.
	app := mustTestApp(t)
	tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
	pkg := app.snap.Sections[0].Items[0]
	app.selectedPkg = &pkg
	app.sheetOpenAt = tt.Now()
	tt.Frame()

	if _, ok := tt.AccessByRole(ui.RoleDialog, pkg.Pname); !ok {
		t.Fatalf("detail sheet: expected RoleDialog labeled %q", pkg.Pname)
	}
	h, ok := tt.AccessByRole(ui.RoleHeading, pkg.Pname)
	if !ok {
		t.Fatalf("detail sheet: expected RoleHeading labeled %q", pkg.Pname)
	}
	if h.Level != 2 {
		t.Errorf("detail sheet: heading %q level = %d, want 2", h.Name, h.Level)
	}
}

func TestAccessibilityIslandProgressAndLiveRegions(t *testing.T) {
	app := mustTestApp(t)
	tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})

	// Expand Caramel Island and verify RoleProgress bounds and labels.
	islandLabel := app.snap.Meta.Hostname + " status island"
	if err := tt.Click(islandLabel); err != nil {
		t.Fatalf("click island to expand: %v", err)
	}
	if !app.island.expanded {
		t.Fatalf("expected island to be expanded")
	}

	prog, ok := tt.AccessByRole(ui.RoleProgress, "")
	if !ok {
		t.Fatalf("expanded island: expected RoleProgress node in accessibility tree")
	}
	if prog.Min != 0 || prog.Max != float64(app.snap.Meta.PackageCount) || prog.Now != float64(app.snap.Meta.LocalCount) {
		t.Errorf("expanded island: RoleProgress range = [%.0f, %.0f] now=%.0f, want [0, %d] now=%d",
			prog.Min, prog.Max, prog.Now, app.snap.Meta.PackageCount, app.snap.Meta.LocalCount)
	}
	if prog.Name == "" || prog.Value == "" {
		t.Errorf("expanded island: RoleProgress missing Name (%q) or Value (%q)", prog.Name, prog.Value)
	}

	// Collapse island before testing live announcements.
	tt.Key(0, ui.KeyEscape)
	if app.island.expanded {
		t.Fatalf("expected island collapsed after Escape")
	}

	// Enable screen reader tracking and clear initial state.
	tt.UseScreenReader()
	if got := tt.Announcements(); len(got) != 0 {
		t.Fatalf("expected no initial announcements, got %v", got)
	}
	if got := tt.Alerts(); len(got) != 0 {
		t.Fatalf("expected no initial alerts, got %v", got)
	}

	// 1. Copy action populates Announcements via RoleStatus (and not Alerts).
	nixTileLabel := app.snap.Meta.NixpkgsRev + " " + app.t("tile.nixpkgs", nil)
	if err := tt.Click(nixTileLabel); err != nil {
		t.Fatalf("click nixpkgs tile %q: %v", nixTileLabel, err)
	}
	wantCopied := app.t("island.copied", map[string]any{"text": app.snap.Meta.NixpkgsRev})
	if got := tt.Announcements(); !slices.Contains(got, wantCopied) {
		t.Fatalf("copy notice: expected Announcements to contain %q, got %v", wantCopied, got)
	}
	if got := tt.Alerts(); len(got) != 0 {
		t.Fatalf("copy notice: expected no Alerts, got %v", got)
	}

	// 2. Refresh success announces progress then completion via RoleStatus.
	done := make(chan struct{}, 1)
	release := make(chan struct{})
	updated := *app.snap
	app.refreshFunc = func(ctx context.Context) (*Snapshot, error) {
		<-release
		return &updated, nil
	}
	app.onRefreshDone = func() {
		done <- struct{}{}
	}
	if err := tt.Click(app.t("toolbar.refresh", nil)); err != nil {
		t.Fatalf("click refresh button: %v", err)
	}
	wantRefreshing := app.t("toolbar.refreshing", nil)
	if got := tt.Announcements(); !slices.Contains(got, wantRefreshing) {
		t.Fatalf("refresh start: expected Announcements to contain %q, got %v", wantRefreshing, got)
	}
	close(release)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("refresh success did not finish")
	}
	tt.Frame()
	wantDone := app.t("island.refreshDone", map[string]any{"count": updated.Meta.PackageCount})
	if got := tt.Announcements(); !slices.Contains(got, wantDone) {
		t.Fatalf("refresh done: expected Announcements to contain %q, got %v", wantDone, got)
	}
	if got := tt.Alerts(); len(got) != 0 {
		t.Fatalf("refresh done: expected no Alerts, got %v", got)
	}

	// 3. Refresh failure populates Alerts via RoleAlert (and not Announcements).
	failRelease := make(chan struct{})
	app.refreshFunc = func(ctx context.Context) (*Snapshot, error) {
		<-failRelease
		return nil, errors.New("nix eval failed")
	}
	if err := tt.Click(app.t("toolbar.refresh", nil)); err != nil {
		t.Fatalf("click refresh button for failure: %v", err)
	}
	_ = tt.Announcements() // consume "Evaluating flake…"
	close(failRelease)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("refresh failure did not finish")
	}
	tt.Frame()
	wantFailed := app.t("island.refreshFailed", nil)
	if got := tt.Alerts(); !slices.Contains(got, wantFailed) {
		t.Fatalf("refresh failure: expected Alerts to contain %q, got %v", wantFailed, got)
	}
	if got := tt.Announcements(); len(got) != 0 {
		t.Fatalf("refresh failure: expected no Announcements, got %v", got)
	}

	// 4. Copying inside the modal Detail Sheet still announces via RoleStatus.
	pkg := app.snap.Sections[0].Items[0]
	app.selectedPkg = &pkg
	app.sheetOpenAt = tt.Now()
	tt.Frame()
	_ = tt.Announcements()
	_ = tt.Alerts()
	if err := tt.Click(app.t("detail.copyName", nil)); err != nil {
		t.Fatalf("click detail copyName: %v", err)
	}
	wantDetailCopied := app.t("island.copied", map[string]any{"text": pkg.Pname})
	if got := tt.Announcements(); !slices.Contains(got, wantDetailCopied) {
		t.Fatalf("detail copy: expected Announcements to contain %q, got %v", wantDetailCopied, got)
	}
}

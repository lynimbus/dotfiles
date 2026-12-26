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
	viewports := []struct {
		name string
		w, h int
	}{
		{"compact-320", 320, 640},
		{"umbriel-487", 487, 900},
		{"narrow-760", 760, 900},
		{"wide-1440", 1440, 960},
	}
	views := []struct {
		name string
		mode activeView
	}{
		{"packages", viewOverview},
		{"settings", viewSettings},
	}
	locales := []string{"en", "zh"}

	assertNoRightOverflow := func(t *testing.T, label string, tt *ui.Tester, winW int) {
		t.Helper()
		for _, a := range tt.AccessAll() {
			if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
				continue
			}
			if a.Bounds.X+a.Bounds.W > float32(winW)+2 {
				t.Errorf("%s: element %q overflows right edge: x=%.1f w=%.1f (win=%d)",
					label, a.Name, a.Bounds.X, a.Bounds.W, winW)
			}
		}
	}

	for _, vp := range viewports {
		for _, v := range views {
			for _, loc := range locales {
				name := fmt.Sprintf("%s/%s/%s", vp.name, v.name, loc)
				t.Run(name, func(t *testing.T) {
					app := mustTestApp(t)
					app.setLocale(loc)
					app.viewMode = v.mode
					tt := newReducedMotionTester(app, vp.w, vp.h)
					if !tt.HasText(app.snap.Meta.Hostname) {
						t.Fatalf("missing hostname %q", app.snap.Meta.Hostname)
					}
					if v.mode == viewOverview {
						_, shown := app.filteredSections()
						if shown != app.snap.Total {
							t.Fatalf("expected %d packages shown, got %d", app.snap.Total, shown)
						}
					}
					assertNoRightOverflow(t, name+"-default", tt, vp.w)

					// Also verify with active refreshing label and active filter chips.
					app.refreshing = true
					app.sectionID = "dev"
					app.query = "git"
					if v.mode == viewOverview {
						app.localOnly = true
					}
					tt.Frame()
					assertNoRightOverflow(t, name+"-refreshing-filtered", tt, vp.w)
				})
			}
		}
	}
}

func TestSettingsChipReflowAndRawCopyAt320px(t *testing.T) {
	const wantRaw = "immutable_heads()=untracked_remote_bookmarks()"
	for _, loc := range []string{"en", "zh"} {
		t.Run(loc, func(t *testing.T) {
			app := mustTestApp(t)
			app.setLocale(loc)
			app.viewMode = viewSettings
			app.query = "immutable_heads"
			tt := newReducedMotionTester(app, 320, 640)

			info, ok := tt.Access(wantRaw)
			if !ok {
				t.Fatalf("expected accessible chip labeled %q without zero-width spaces", wantRaw)
			}
			if strings.ContainsRune(info.Name, '\u200b') {
				t.Fatalf("accessible label must not contain zero-width spaces: %q", info.Name)
			}
			if info.Bounds.X+info.Bounds.W > 322 {
				t.Fatalf("chip %q overflows 320px viewport: x=%.1f w=%.1f", wantRaw, info.Bounds.X, info.Bounds.W)
			}
			// Scroll the chip into the 640px tall viewport before clicking.
			if info.Bounds.Y+info.Bounds.H > 620 {
				app.mainScroll.Y = info.Bounds.Y - 400
				tt.Frame()
			}
			if err := tt.Click(wantRaw); err != nil {
				t.Fatalf("click chip %q: %v", wantRaw, err)
			}
			if got := tt.Clipboard(); got != wantRaw {
				t.Fatalf("clipboard = %q, want exact raw %q", got, wantRaw)
			}
		})
	}
}

func TestTopBarFiltersLiveScenarioCountsAndScrollReset(t *testing.T) {
	t.Run("topbar-local-toggle-live-counts-and-empty-state", func(t *testing.T) {
		app := mustTestApp(t)
		app.setLocale("en")
		tt := newReducedMotionTester(app, 1280, 900)

		app.mainScroll.Y = 320
		localLabel := app.t("toolbar.localOnly", nil)
		if err := tt.Click(localLabel); err != nil {
			t.Fatalf("click topbar local-only toggle %q: %v", localLabel, err)
		}
		if !app.localOnly {
			t.Fatalf("expected localOnly=true after clicking top bar toggle")
		}
		if app.mainScroll.Y != 0 {
			t.Fatalf("expected mainScroll.Y reset to 0 on localOnly toggle, got %.1f", app.mainScroll.Y)
		}
		tt.Frame()
		info, ok := tt.Access(localLabel)
		if !ok || !info.Checked {
			t.Fatalf("expected top bar local-only toggle Checked=true, got ok=%v checked=%v selected=%v", ok, info.Checked, info.Selected)
		}

		total, counts := app.scenarioPkgCounts()
		if total != app.snap.Meta.LocalCount {
			t.Fatalf("scenarioPkgCounts total = %d, want %d", total, app.snap.Meta.LocalCount)
		}
		for _, emptySec := range []string{"shell", "gaming", "core"} {
			if counts[emptySec] != 0 {
				t.Errorf("expected 0 local packages in %q, got %d", emptySec, counts[emptySec])
			}
		}

		// Selecting an empty scenario under localOnly with empty query shows local-specific empty state.
		if err := tt.Click(app.t("sections.shell", nil)); err != nil {
			t.Fatalf("click shell scenario: %v", err)
		}
		wantEmpty := app.t("empty.localInSection", map[string]any{"section": app.t("sections.shell", nil)})
		if !tt.HasText(wantEmpty) {
			t.Fatalf("expected local-in-section empty message %q", wantEmpty)
		}
		if tt.HasText(app.t("empty.packages", nil)) {
			t.Fatalf("must not blame search when query is empty")
		}
	})

	t.Run("query-change-resets-scroll", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		app.mainScroll.Y = 420
		app.query = "git"
		tt.Frame()
		if app.mainScroll.Y != 0 {
			t.Fatalf("expected mainScroll.Y=0 after query change, got %.1f", app.mainScroll.Y)
		}
	})

	t.Run("island-shows-settings-panel-counts", func(t *testing.T) {
		app := mustTestApp(t)
		app.setLocale("en")
		app.viewMode = viewSettings
		tt := newReducedMotionTester(app, 1280, 900)

		allPanels, _ := app.cachedSettingsPanels()
		wantTotal := app.t("island.panels", map[string]any{"count": len(allPanels)})
		if !tt.HasText(wantTotal) {
			t.Fatalf("expected Caramel Island to display %q in Settings view", wantTotal)
		}

		app.sectionID = "gaming"
		tt.Frame()
		wantFiltered := app.t("island.filtered", map[string]any{"shown": 1, "count": len(allPanels)})
		if !tt.HasText(wantFiltered) {
			t.Fatalf("expected Caramel Island to display %q when Settings filtered", wantFiltered)
		}
	})
}

func TestStickySortAndActiveFilterChips(t *testing.T) {
	t.Run("sort-cycling-order-and-non-mutation", func(t *testing.T) {
		app := mustTestApp(t)
		app.setLocale("en")
		tt := newReducedMotionTester(app, 1280, 900)

		// Snapshot order backup to verify a.snap is never mutated.
		origFirstSec := make([]string, len(app.snap.Sections[0].Items))
		for i, p := range app.snap.Sections[0].Items {
			origFirstSec[i] = p.Pname
		}

		// Default -> Name A-Z
		if err := tt.Click(app.sortLabel()); err != nil {
			t.Fatalf("click sort 1: %v", err)
		}
		if app.sortMode != SortNameAsc {
			t.Fatalf("sortMode = %q, want %q", app.sortMode, SortNameAsc)
		}
		secs, _ := app.filteredSections()
		for _, sec := range secs {
			for i := 1; i < len(sec.Items); i++ {
				if strings.ToLower(sec.Items[i-1].Pname) > strings.ToLower(sec.Items[i].Pname) {
					t.Fatalf("SortNameAsc out of order in %s: %q before %q", sec.ID, sec.Items[i-1].Pname, sec.Items[i].Pname)
				}
			}
		}

		// Name A-Z -> Name Z-A
		if err := tt.Click(app.sortLabel()); err != nil {
			t.Fatalf("click sort 2: %v", err)
		}
		if app.sortMode != SortNameDesc {
			t.Fatalf("sortMode = %q, want %q", app.sortMode, SortNameDesc)
		}
		secs, _ = app.filteredSections()
		for _, sec := range secs {
			for i := 1; i < len(sec.Items); i++ {
				if strings.ToLower(sec.Items[i-1].Pname) < strings.ToLower(sec.Items[i].Pname) {
					t.Fatalf("SortNameDesc out of order in %s: %q before %q", sec.ID, sec.Items[i-1].Pname, sec.Items[i].Pname)
				}
			}
		}

		// Name Z-A -> Local first
		if err := tt.Click(app.sortLabel()); err != nil {
			t.Fatalf("click sort 3: %v", err)
		}
		if app.sortMode != SortLocalFirst {
			t.Fatalf("sortMode = %q, want %q", app.sortMode, SortLocalFirst)
		}
		secs, _ = app.filteredSections()
		for _, sec := range secs {
			seenNonLocal := false
			for _, p := range sec.Items {
				if !p.Local {
					seenNonLocal = true
				} else if seenNonLocal {
					t.Fatalf("SortLocalFirst placed local package %q after non-local in %s", p.Pname, sec.ID)
				}
			}
		}

		// Local first -> Default
		if err := tt.Click(app.sortLabel()); err != nil {
			t.Fatalf("click sort 4: %v", err)
		}
		if app.sortMode != SortDefault {
			t.Fatalf("sortMode = %q, want %q", app.sortMode, SortDefault)
		}

		// Underlying snapshot must be completely unchanged.
		for i, p := range app.snap.Sections[0].Items {
			if p.Pname != origFirstSec[i] {
				t.Fatalf("a.snap mutated at index %d: got %q, want %q", i, p.Pname, origFirstSec[i])
			}
		}

		// Sort chip must be hidden in Settings view.
		app.viewMode = viewSettings
		tt.Frame()
		if _, ok := tt.Access(app.sortLabel()); ok {
			t.Fatalf("sort chip should be hidden in Settings view")
		}
	})

	t.Run("sort-persists-across-restart", func(t *testing.T) {
		cfgDir := t.TempDir()
		t.Setenv("XDG_CONFIG_HOME", cfgDir)
		t.Setenv("HOME", cfgDir)

		tr, err := loadI18n()
		if err != nil {
			t.Fatalf("loadI18n: %v", err)
		}
		snap, err := parseSnapshot(embeddedSnapshot)
		if err != nil {
			t.Fatalf("parseSnapshot: %v", err)
		}

		app1 := newOverviewApp(snap, tr, "", time.Time{}, false, true)
		t.Cleanup(app1.icons.Close)
		app1.cycleSortMode() // SortNameAsc
		app1.cycleSortMode() // SortNameDesc

		app2 := newOverviewApp(snap, tr, "", time.Time{}, false, true)
		t.Cleanup(app2.icons.Close)
		if app2.sortMode != SortNameDesc {
			t.Fatalf("restarted app sortMode = %q, want %q", app2.sortMode, SortNameDesc)
		}
	})

	t.Run("active-filter-chips-dismiss-and-clear-all", func(t *testing.T) {
		app := mustTestApp(t)
		app.setLocale("en")
		app.localOnly = true
		app.sectionID = "dev"
		app.query = "git"
		tt := newReducedMotionTester(app, 1280, 900)

		// All three chips and Clear all should be present.
		removeLocal := app.t("toolbar.removeFilter", map[string]any{"filter": app.t("toolbar.localOnly", nil)})
		removeSection := app.t("toolbar.removeFilter", map[string]any{"filter": app.t("sections.dev", nil)})
		removeQuery := app.t("toolbar.removeFilter", map[string]any{"filter": "git"})
		clearAll := app.t("toolbar.clearAll", nil)

		for _, lbl := range []string{removeLocal, removeSection, removeQuery, clearAll} {
			if _, ok := tt.Access(lbl); !ok {
				t.Fatalf("expected active filter control %q to be rendered", lbl)
			}
		}

		// Dismissing local-only chip clears only localOnly.
		if err := tt.Click(removeLocal); err != nil {
			t.Fatalf("click remove local chip: %v", err)
		}
		if app.localOnly || app.sectionID != "dev" || app.query != "git" {
			t.Fatalf("unexpected state after removing local chip: localOnly=%v sectionID=%q query=%q",
				app.localOnly, app.sectionID, app.query)
		}

		// Clicking Clear all resets remaining filters and hides the chip row.
		if err := tt.Click(clearAll); err != nil {
			t.Fatalf("click clear all: %v", err)
		}
		if app.localOnly || app.sectionID != "" || app.query != "" {
			t.Fatalf("expected all filters cleared, got localOnly=%v sectionID=%q query=%q",
				app.localOnly, app.sectionID, app.query)
		}
		if _, ok := tt.Access(clearAll); ok {
			t.Fatalf("expected Clear all chip hidden after resetting filters")
		}
	})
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

		// SortMode change invalidates filteredSections cache.
		app.sortMode = SortNameAsc
		ascSecs, _ := app.filteredSections()
		app.sortMode = SortNameDesc
		descSecs, _ := app.filteredSections()
		if len(ascSecs) > 0 && len(ascSecs[0].Items) > 1 &&
			ascSecs[0].Items[0].Pname == descSecs[0].Items[0].Pname {
			t.Fatalf("expected filteredSections cache to invalidate on sortMode change")
		}
		app.sortMode = SortDefault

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

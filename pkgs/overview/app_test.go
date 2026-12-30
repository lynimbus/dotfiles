package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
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
	strPtr := func(s string) *string { return &s }

	t.Run("nixpkgs-package-actions-and-snippets", func(t *testing.T) {
		app := mustTestApp(t)
		tt := ui.NewTester(app.view, 1280, 900)

		// Find a nixpkgs package with a non-empty version and section.
		var pkg Package
		found := false
		for _, sec := range app.snap.Sections {
			for _, p := range sec.Items {
				if !p.Local && strVal(p.Version) != "" && p.Section != "" {
					pkg = p
					found = true
					break
				}
			}
			if found {
				break
			}
		}
		if !found {
			t.Fatalf("no nixpkgs package with version and section found in snapshot")
		}

		app.selectedPkg = &pkg
		app.sheetOpenAt = tt.Now()
		app.mainScroll.Y = 240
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
		if err := tt.Click(app.t("detail.copyVersion", nil)); err != nil {
			t.Fatalf("click copy version: %v", err)
		}
		wantVer := pkg.Pname + " " + strVal(pkg.Version)
		if got := tt.Clipboard(); got != wantVer {
			t.Fatalf("copyVersion clipboard expected %q, got %q", wantVer, got)
		}

		// Nixpkgs snippets: nix-shell -p <pname> and pkgs.<pname>.
		wantShell := "nix-shell -p " + pkg.Pname
		wantAttr := "pkgs." + pkg.Pname
		if !tt.HasText(wantShell) || !tt.HasText(wantAttr) {
			t.Fatalf("expected nixpkgs snippets %q and %q in detail sheet", wantShell, wantAttr)
		}
		if err := tt.Click(app.t("detail.copyNixShell", nil)); err != nil {
			t.Fatalf("click copyNixShell: %v", err)
		}
		if got := tt.Clipboard(); got != wantShell {
			t.Fatalf("copyNixShell clipboard expected %q, got %q", wantShell, got)
		}
		if err := tt.Click(app.t("detail.copyNixAttr", nil)); err != nil {
			t.Fatalf("click copyNixAttr: %v", err)
		}
		if got := tt.Clipboard(); got != wantAttr {
			t.Fatalf("copyNixAttr clipboard expected %q, got %q", wantAttr, got)
		}

		if hp := strVal(pkg.Homepage); hp != "" {
			if err := tt.Click(app.t("detail.openHomepage", nil)); err != nil {
				t.Fatalf("click open homepage: %v", err)
			}
			if !slices.Contains(tt.OpenedURLs(), hp) {
				t.Fatalf("expected opened URL %q, got %v", hp, tt.OpenedURLs())
			}
		}

		// Filter section switches to overview, sets sectionID, resets scroll, and closes sheet.
		app.viewMode = viewSettings
		tt.Frame()
		if err := tt.Click(app.t("detail.filterSection", nil)); err != nil {
			t.Fatalf("click filterSection: %v", err)
		}
		if app.selectedPkg != nil {
			t.Fatalf("expected filterSection to close detail sheet")
		}
		if app.viewMode != viewOverview || app.sectionID != pkg.Section || app.mainScroll.Y != 0 {
			t.Fatalf("expected viewOverview, sectionID=%q, mainScroll.Y=0; got view=%v section=%q scroll=%.1f",
				pkg.Section, app.viewMode, app.sectionID, app.mainScroll.Y)
		}

		// Escape closes the detail sheet.
		app.selectedPkg = &pkg
		app.sheetOpenAt = tt.Now()
		tt.Frame()
		tt.Key(0, ui.KeyEscape)
		if app.selectedPkg != nil {
			t.Fatalf("expected Escape to close detail sheet")
		}
	})

	t.Run("local-package-and-empty-fields", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 760, 900)

		// Local package with module path and empty version.
		localWithMod := Package{
			Pname:       "local-tool",
			Description: strPtr("Local repo tool"),
			Local:       true,
			Section:     "dev",
			Module:      strPtr("modules/dev/local-tool.nix"),
		}
		app.selectedPkg = &localWithMod
		app.sheetOpenAt = tt.Now()
		tt.Frame()

		// Empty version must omit detail.copyVersion.
		if _, ok := tt.Access(app.t("detail.copyVersion", nil)); ok {
			t.Fatalf("expected detail.copyVersion to be omitted when Version is nil/empty")
		}
		// Local package must not render nix-shell snippet.
		if _, ok := tt.Access(app.t("detail.copyNixShell", nil)); ok {
			t.Fatalf("expected copyNixShell to be omitted for local packages")
		}
		// Module path and pkgs.<pname> snippets copy cleanly.
		if err := tt.Click(app.t("detail.copyModulePath", nil)); err != nil {
			t.Fatalf("click copyModulePath: %v", err)
		}
		if got := tt.Clipboard(); got != "modules/dev/local-tool.nix" {
			t.Fatalf("copyModulePath clipboard expected %q, got %q", "modules/dev/local-tool.nix", got)
		}
		if err := tt.Click(app.t("detail.copyNixAttr", nil)); err != nil {
			t.Fatalf("click copyNixAttr: %v", err)
		}
		if got := tt.Clipboard(); got != "pkgs.local-tool" {
			t.Fatalf("copyNixAttr clipboard expected %q, got %q", "pkgs.local-tool", got)
		}

		// Narrow 760px viewport must have zero horizontal overflow.
		for _, a := range tt.AccessAll() {
			if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
				continue
			}
			if a.Bounds.X+a.Bounds.W > 760+2 {
				t.Errorf("narrow detail sheet element %q overflows right edge: x=%.1f w=%.1f (win=760)",
					a.Name, a.Bounds.X, a.Bounds.W)
			}
		}

		// Local package without module omits copyModulePath.
		localNoMod := Package{
			Pname:       "local-no-mod",
			Description: strPtr("Local tool without module"),
			Local:       true,
			Section:     "dev",
		}
		app.selectedPkg = &localNoMod
		tt.Frame()
		if _, ok := tt.Access(app.t("detail.copyModulePath", nil)); ok {
			t.Fatalf("expected copyModulePath to be omitted when Module is nil/empty")
		}
		if err := tt.Click(app.t("detail.copyNixAttr", nil)); err != nil {
			t.Fatalf("click copyNixAttr on local-no-mod: %v", err)
		}
		if got := tt.Clipboard(); got != "pkgs.local-no-mod" {
			t.Fatalf("copyNixAttr clipboard expected %q, got %q", "pkgs.local-no-mod", got)
		}
	})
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

	t.Run("overview-rows-and-pkg-index", func(t *testing.T) {
		app := mustTestApp(t)

		// Precomputed pkgIndexEntry carries trimmedHomepage and licenseText.
		idx := app.ensurePkgIndex()
		var checkedFooter int
		for _, sec := range app.snap.Sections {
			for _, pkg := range sec.Items {
				entry, ok := idx.entryByKey[pkgKey{section: pkg.Section, pname: pkg.Pname}]
				if !ok {
					t.Fatalf("missing pkgIndexEntry for %s/%s", pkg.Section, pkg.Pname)
				}
				wantHP := ""
				if hp := strVal(pkg.Homepage); hp != "" {
					wantHP = trimHomepage(hp)
				}
				if entry.trimmedHomepage != wantHP {
					t.Fatalf("%s trimmedHomepage = %q, want %q", pkg.Pname, entry.trimmedHomepage, wantHP)
				}
				wantLic := ""
				if len(pkg.License) > 0 {
					for i, l := range pkg.License {
						if i > 0 {
							wantLic += ", "
						}
						wantLic += l
					}
				}
				if entry.licenseText != wantLic {
					t.Fatalf("%s licenseText = %q, want %q", pkg.Pname, entry.licenseText, wantLic)
				}
				if wantHP != "" || wantLic != "" {
					checkedFooter++
				}
			}
		}
		if checkedFooter == 0 {
			t.Fatalf("expected at least one package with homepage or license in snapshot")
		}

		// overviewRowsCache reuses slice for identical inputs and invalidates on cols or filter changes.
		rows3 := app.overviewRows(3)
		rows3Again := app.overviewRows(3)
		if len(rows3) == 0 || &rows3[0] != &rows3Again[0] {
			t.Fatalf("expected overviewRows(3) to reuse cached slice on unchanged inputs")
		}
		rows2 := app.overviewRows(2)
		if len(rows2) <= len(rows3) {
			t.Fatalf("expected 2-column layout to have more rows than 3-column layout (%d vs %d)", len(rows2), len(rows3))
		}
		rows1 := app.overviewRows(1)
		if len(rows1) <= len(rows2) {
			t.Fatalf("expected 1-column layout to have more rows than 2-column layout (%d vs %d)", len(rows1), len(rows2))
		}

		app.query = "zzzz-no-match"
		emptyRows := app.overviewRows(3)
		if len(emptyRows) != 3 || emptyRows[2].kind != overviewRowEmpty {
			t.Fatalf("expected 3 rows ending in overviewRowEmpty for empty query, got %d", len(emptyRows))
		}
	})
}

func TestOverviewPackageGridVirtualization(t *testing.T) {
	app := mustTestApp(t)
	tt := newReducedMotionTester(app, 1280, 900)
	// Second frame settles ui.List measured row heights so only visible + overscan rows remain mounted.
	tt.Frame()

	allPkgs := make(map[string]bool, app.snap.Total)
	for _, sec := range app.snap.Sections {
		for _, pkg := range sec.Items {
			allPkgs[pkg.Pname] = true
		}
	}

	mountedCards := func() map[string]ui.AccessInfo {
		found := make(map[string]ui.AccessInfo)
		for _, a := range tt.AccessAll() {
			if a.Role == ui.RoleButton && allPkgs[a.Name] {
				found[a.Name] = a
			}
		}
		return found
	}

	// 1. At 1280x900, only visible rows + listOverscan=2 should be mounted, far fewer than all 114 packages.
	initial := mountedCards()
	if len(initial) == 0 {
		t.Fatalf("expected visible package cards at top of overview, got 0")
	}
	if len(initial) >= app.snap.Total/2 {
		t.Fatalf("expected virtualized overview to mount far fewer than %d cards, got %d", app.snap.Total, len(initial))
	}

	lastSec := app.snap.Sections[len(app.snap.Sections)-1]
	lastPkg := lastSec.Items[len(lastSec.Items)-1]
	if _, mounted := initial[lastPkg.Pname]; mounted {
		t.Fatalf("expected last-section package %q not to be mounted at scroll top", lastPkg.Pname)
	}

	// 2. Scroll to reveal the last section, verify card click opens detail sheet and Escape restores focus.
	rows := app.overviewRows(3)
	lastRowIdx := -1
	for i, r := range rows {
		if r.kind == overviewRowPackageChunk && r.sectionID == lastSec.ID {
			lastRowIdx = i
		}
	}
	if lastRowIdx < 0 {
		t.Fatalf("could not find package row for last section %q", lastSec.ID)
	}
	app.overviewList.ScrollTo(lastRowIdx, ui.End)
	tt.Frame()
	tt.Frame()

	scrolled := mountedCards()
	if _, mounted := scrolled[lastPkg.Pname]; !mounted {
		t.Fatalf("expected last-section package %q to be mounted after scrolling to row %d", lastPkg.Pname, lastRowIdx)
	}
	firstPkg := app.snap.Sections[0].Items[0]
	if _, mounted := scrolled[firstPkg.Pname]; mounted {
		t.Fatalf("expected first-section package %q to be unmounted after scrolling to bottom", firstPkg.Pname)
	}

	if err := tt.Click(lastPkg.Pname); err != nil {
		t.Fatalf("click revealed package card %q: %v", lastPkg.Pname, err)
	}
	if app.selectedPkg == nil || app.selectedPkg.Pname != lastPkg.Pname {
		t.Fatalf("expected detail sheet for %q after click, got %+v", lastPkg.Pname, app.selectedPkg)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.selectedPkg != nil {
		t.Fatalf("expected Escape to close detail sheet")
	}
	if !tt.Focused(lastPkg.Pname) {
		t.Fatalf("expected focus restored to %q after closing detail sheet", lastPkg.Pname)
	}

	// 3. Clicking a shelf filter resets scroll back to the top.
	if err := tt.Click(app.t("sections."+app.snap.Sections[0].ID, nil)); err != nil {
		t.Fatalf("click first section shelf: %v", err)
	}
	tt.Frame()
	afterSection := mountedCards()
	if _, mounted := afterSection[firstPkg.Pname]; !mounted {
		t.Fatalf("expected first-section package %q visible after shelf switch and scroll reset", firstPkg.Pname)
	}
	// Reset back to All sections.
	if err := tt.Click(app.t("nav.allSections", nil)); err != nil {
		t.Fatalf("click all sections: %v", err)
	}
	tt.Frame()

	// 4. Viewport resizes across column breakpoints update cols with no horizontal overflow
	// and preserve exact card widths on partial trailing rows.
	for _, vp := range []struct {
		w, h     int
		wantCols int
	}{
		{1280, 900, 3},
		{800, 900, 2},
		{520, 900, 1},
		{1280, 900, 3},
	} {
		tt.SetSize(vp.w, vp.h)
		tt.Frame()
		tt.Frame()
		if app.overviewRowCache.cols != vp.wantCols {
			t.Fatalf("viewport %dx%d: overviewRowCache.cols = %d, want %d", vp.w, vp.h, app.overviewRowCache.cols, vp.wantCols)
		}
		for _, a := range tt.AccessAll() {
			if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
				continue
			}
			if a.Bounds.X+a.Bounds.W > float32(vp.w)+2 {
				t.Errorf("viewport %dx%d: element %q overflows right edge: x=%.1f w=%.1f",
					vp.w, vp.h, a.Name, a.Bounds.X, a.Bounds.W)
			}
		}
	}

	// Verify partial trailing row card width matches full row card width in 3-column layout.
	// Find a section whose item count is not a multiple of 3.
	for _, sec := range app.snap.Sections {
		if len(sec.Items) > 3 && len(sec.Items)%3 != 0 {
			app.sectionID = sec.ID
			app.resetMainScroll()
			tt.Frame()
			tt.Frame()
			// Scroll to bottom of this section so the partial trailing row is visible.
			secRows := app.overviewRows(3)
			app.overviewList.ScrollTo(len(secRows)-2, ui.End)
			tt.Frame()
			tt.Frame()
			cards := mountedCards()
			fullPkg := sec.Items[len(sec.Items)-len(sec.Items)%3-1]
			partialPkg := sec.Items[len(sec.Items)-1]
			fullInfo, okFull := cards[fullPkg.Pname]
			partialInfo, okPartial := cards[partialPkg.Pname]
			if okFull && okPartial {
				diff := fullInfo.Bounds.W - partialInfo.Bounds.W
				if diff < 0 {
					diff = -diff
				}
				if diff > 1.5 {
					t.Fatalf("partial row card %q width %.1f differs from full row card %q width %.1f",
						partialPkg.Pname, partialInfo.Bounds.W, fullPkg.Pname, fullInfo.Bounds.W)
				}
			}
			break
		}
	}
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

func TestBuildShelfItems(t *testing.T) {
	t.Run("overview-mode", func(t *testing.T) {
		app := mustTestApp(t)
		app.viewMode = viewOverview
		app.sectionID = ""

		shelves, activeIdx := app.buildShelfItems()
		if len(shelves) != len(app.snap.Sections)+1 {
			t.Fatalf("expected %d shelves, got %d", len(app.snap.Sections)+1, len(shelves))
		}
		if activeIdx != 0 {
			t.Fatalf("expected activeIdx 0 for all sections, got %d", activeIdx)
		}
		if shelves[0].id != "" || shelves[0].label != app.t("nav.allSections", nil) || shelves[0].count != app.snap.Meta.PackageCount {
			t.Fatalf("unexpected all-sections item: %+v", shelves[0])
		}
		for i, sec := range app.snap.Sections {
			got := shelves[i+1]
			if got.id != sec.ID || got.label != app.t("sections."+sec.ID, nil) || got.count != len(sec.Items) {
				t.Fatalf("shelf[%d] = %+v, want id=%q count=%d", i+1, got, sec.ID, len(sec.Items))
			}
		}

		targetIdx := len(app.snap.Sections) - 1
		app.sectionID = app.snap.Sections[targetIdx].ID
		_, activeIdx = app.buildShelfItems()
		if activeIdx != targetIdx+1 {
			t.Fatalf("expected activeIdx %d for section %q, got %d", targetIdx+1, app.sectionID, activeIdx)
		}
	})

	t.Run("settings-mode", func(t *testing.T) {
		app := mustTestApp(t)
		app.viewMode = viewSettings
		app.sectionID = "gaming"

		allPanels, counts := app.cachedSettingsPanels()
		shelves, activeIdx := app.buildShelfItems()
		if len(shelves) != len(app.snap.Sections)+1 {
			t.Fatalf("expected %d shelves, got %d", len(app.snap.Sections)+1, len(shelves))
		}
		if shelves[0].id != "" || shelves[0].count != len(allPanels) {
			t.Fatalf("unexpected settings all-sections item: %+v (want count=%d)", shelves[0], len(allPanels))
		}
		wantActive := 0
		for i, sec := range app.snap.Sections {
			got := shelves[i+1]
			if got.id != sec.ID || got.count != counts[sec.ID] {
				t.Fatalf("settings shelf[%d] = %+v, want id=%q count=%d", i+1, got, sec.ID, counts[sec.ID])
			}
			if sec.ID == "gaming" {
				wantActive = i + 1
			}
		}
		if activeIdx != wantActive {
			t.Fatalf("expected activeIdx %d for gaming, got %d", wantActive, activeIdx)
		}
	})

	t.Run("unknown-section-falls-back-to-zero", func(t *testing.T) {
		app := mustTestApp(t)
		app.sectionID = "does-not-exist"

		_, activeIdx := app.buildShelfItems()
		if activeIdx != 0 {
			t.Fatalf("expected activeIdx 0 for unknown sectionID, got %d", activeIdx)
		}
	})

	t.Run("empty-sections", func(t *testing.T) {
		for _, mode := range []activeView{viewOverview, viewSettings} {
			app := mustTestApp(t)
			app.viewMode = mode
			app.sectionID = "missing"
			app.snap = &Snapshot{Meta: Meta{Hostname: "test", PackageCount: 0}}

			shelves, activeIdx := app.buildShelfItems()
			if len(shelves) != 1 {
				t.Fatalf("mode %v: expected 1 leading shelf item, got %d", mode, len(shelves))
			}
			if shelves[0].id != "" || shelves[0].label != app.t("nav.allSections", nil) {
				t.Fatalf("mode %v: unexpected leading shelf item %+v", mode, shelves[0])
			}
			if activeIdx != 0 {
				t.Fatalf("mode %v: expected activeIdx 0, got %d", mode, activeIdx)
			}
		}
	})
}

func TestShelfSelectionWideAndNarrow(t *testing.T) {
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

			target := app.snap.Sections[0]
			targetLabel := app.t("sections."+target.ID, nil)

			app.mainScroll.Y = 120
			tt.Frame()
			if err := tt.Click(targetLabel); err != nil {
				t.Fatalf("%s: click shelf %q: %v", tc.name, targetLabel, err)
			}
			if app.sectionID != target.ID {
				t.Fatalf("%s: expected sectionID %q, got %q", tc.name, target.ID, app.sectionID)
			}
			if app.mainScroll.Y != 0 {
				t.Fatalf("%s: expected mainScroll.Y reset to 0, got %v", tc.name, app.mainScroll.Y)
			}

			app.mainScroll.Y = 85
			tt.Frame()
			allLabel := app.t("nav.allSections", nil)
			if err := tt.Click(allLabel); err != nil {
				t.Fatalf("%s: click all sections %q: %v", tc.name, allLabel, err)
			}
			if app.sectionID != "" {
				t.Fatalf("%s: expected sectionID cleared, got %q", tc.name, app.sectionID)
			}
			if app.mainScroll.Y != 0 {
				t.Fatalf("%s: expected mainScroll.Y reset to 0 after clicking all sections, got %v", tc.name, app.mainScroll.Y)
			}
		})
	}
}

func newTextScaleTester(app *OverviewApp, w, h int, scale float32) *ui.Tester {
	return ui.NewTesterWith(app.view, w, h, ui.TesterOptions{
		Preferences: ui.Preferences{
			ReduceMotion: true,
			TextScale:    scale,
		},
	})
}

func mustFindBounds(t *testing.T, tt *ui.Tester, label string) ui.Rect {
	t.Helper()
	if r, ok := tt.Find(label); ok && r.W > 0 && r.H > 0 {
		return r
	}
	for _, a := range tt.AccessAll() {
		if a.Name == label && a.Bounds.W > 0 && a.Bounds.H > 0 {
			return a.Bounds
		}
	}
	t.Fatalf("element %q not found with positive bounds", label)
	return ui.Rect{}
}

func assertNoHorizontalOverflow(t *testing.T, tt *ui.Tester, winW int, contextLabel string) {
	t.Helper()
	for _, a := range tt.AccessAll() {
		if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
			continue
		}
		if a.Bounds.X+a.Bounds.W > float32(winW)+2 {
			t.Errorf("%s: element %q overflows right edge: x=%.1f w=%.1f (win=%d)",
				contextLabel, a.Name, a.Bounds.X, a.Bounds.W, winW)
		}
	}
}

func TestTextScaleThemeAndControls(t *testing.T) {
	t.Run("non-positive-text-scale-normalizes-to-1", func(t *testing.T) {
		for _, scale := range []float32{0, -1.5} {
			app := mustTestApp(t)
			_ = newTextScaleTester(app, 1280, 900, scale)
			if app.cachedTheme == nil {
				t.Fatalf("scale=%.1f: expected cachedTheme to be populated", scale)
			}
			if app.cachedTextScale != 1 {
				t.Fatalf("scale=%.1f: expected normalized cachedTextScale=1, got %.2f", scale, app.cachedTextScale)
			}
			if math.Abs(float64(app.cachedTheme.FontSize-14.0)) > 0.01 {
				t.Fatalf("scale=%.1f: expected FontSize=14.0, got %.2f", scale, app.cachedTheme.FontSize)
			}
		}
	})

	type metrics struct {
		fontSize       float32
		searchH        float32
		viewTabH       float32
		langTabH       float32
		shelfH         float32
		chipH          float32
		pkgCardH       float32
		resetBtnH      float32
		errRetryH      float32
		errCopyH       float32
		errDismissH    float32
		detailBtnH     float32
		detailProgH    float32
		detailMoreH    float32
		detailSrcLinkH float32
		menuItemH      float32
		narrowChipH    float32
	}

	measure := func(t *testing.T, scale float32) metrics {
		t.Helper()
		app := mustTestApp(t)
		tt := newTextScaleTester(app, 1280, 900, scale)
		assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("wide-overview-%.1fx", scale))

		pkg := app.snap.Sections[0].Items[0]
		m := metrics{
			fontSize: app.cachedTheme.FontSize,
			searchH:  mustFindBounds(t, tt, app.t("search.placeholder", nil)).H,
			viewTabH: mustFindBounds(t, tt, app.t("nav.installed", nil)).H,
			langTabH: mustFindBounds(t, tt, "English").H,
			shelfH:   mustFindBounds(t, tt, app.t("nav.allSections", nil)).H,
			chipH:    mustFindBounds(t, tt, app.t("toolbar.refresh", nil)).H,
			pkgCardH: mustFindBounds(t, tt, pkg.Pname).H,
		}

		// Refresh Error Banner buttons scale monotonically without overflow.
		app.refreshErr = "exit status 1: flake evaluation failed at /etc/nixos/flake.nix:42"
		app.refreshErrDismissed = false
		tt.Frame()
		assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("wide-err-banner-%.1fx", scale))
		m.errRetryH = mustFindBounds(t, tt, app.t("error.retry", nil)).H
		m.errCopyH = mustFindBounds(t, tt, app.t("error.copy", nil)).H
		m.errDismissH = mustFindBounds(t, tt, app.t("error.dismiss", nil)).H
		app.refreshErr = ""
		tt.Frame()

		// Empty-state reset button.
		app.query = "zzzz-nothing-matches"
		tt.Frame()
		m.resetBtnH = mustFindBounds(t, tt, app.t("empty.reset", nil)).H
		app.query = ""
		tt.Frame()

		// Settings view overflow check.
		app.viewMode = viewSettings
		tt.Frame()
		assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("wide-settings-%.1fx", scale))
		app.viewMode = viewOverview
		tt.Frame()

		// Detail sheet action buttons, provided programs, source link, and Nix snippets.
		richPkg := pkg
		richPkg.Programs = []string{"prog-a", "prog-b", "prog-c", "prog-d", "prog-e", "prog-f", "prog-g", "prog-h", "prog-i", "prog-j"}
		mainProg := "prog-a"
		richPkg.MainProgram = &mainProg
		pos := "/nix/store/00000000000000000000000000000000-source/pkgs/by-name/gi/git/package.nix:42"
		richPkg.Position = &pos
		richPkg.Local = false
		srcDisplay, _, _, _ := app.packageSourceTarget(richPkg)
		app.selectedPkg = &richPkg
		app.sheetProgramsExpanded = false
		app.sheetOpenAt = tt.Now()
		tt.Frame()
		assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("wide-detail-%.1fx", scale))
		m.detailBtnH = mustFindBounds(t, tt, app.t("detail.copyName", nil)).H
		m.detailProgH = mustFindBounds(t, tt, "prog-a").H
		m.detailMoreH = mustFindBounds(t, tt, app.t("detail.showMorePrograms", map[string]any{"count": len(richPkg.Programs) - 8})).H
		m.detailSrcLinkH = mustFindBounds(t, tt, srcDisplay).H
		app.selectedPkg = nil
		tt.Frame()

		// Context menu items.
		app.menuPkg = &pkg
		app.menuX, app.menuY = 400, 300
		app.menuOpenAt = tt.Now()
		tt.Frame()
		assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("wide-menu-%.1fx", scale))
		m.menuItemH = mustFindBounds(t, tt, app.t("menu.copyName", nil)).H
		app.menuPkg = nil
		tt.Frame()

		// Narrow viewport (<860px) overview, error banner, detail sheet (with long source path), and settings overflow.
		narrowApp := mustTestApp(t)
		ntt := newTextScaleTester(narrowApp, 760, 900, scale)
		assertNoHorizontalOverflow(t, ntt, 760, fmt.Sprintf("narrow-overview-%.1fx", scale))
		m.narrowChipH = mustFindBounds(t, ntt, narrowApp.t("nav.allSections", nil)).H

		narrowApp.refreshErr = "exit status 1: narrow flake refresh error"
		narrowApp.refreshErrDismissed = false
		ntt.Frame()
		assertNoHorizontalOverflow(t, ntt, 760, fmt.Sprintf("narrow-err-banner-%.1fx", scale))
		narrowApp.refreshErr = ""

		narrowDetailPkg := richPkg
		longPos := "/nix/store/00000000000000000000000000000000-source/pkgs/by-name/ve/very-long-package-directory-name/package.nix:42"
		narrowDetailPkg.Position = &longPos
		narrowApp.selectedPkg = &narrowDetailPkg
		narrowApp.sheetProgramsExpanded = false
		narrowApp.sheetOpenAt = ntt.Now()
		ntt.Frame()
		assertNoHorizontalOverflow(t, ntt, 760, fmt.Sprintf("narrow-detail-%.1fx", scale))
		narrowApp.selectedPkg = nil

		narrowApp.viewMode = viewSettings
		ntt.Frame()
		assertNoHorizontalOverflow(t, ntt, 760, fmt.Sprintf("narrow-settings-%.1fx", scale))

		return m
	}

	m1 := measure(t, 1.0)
	m15 := measure(t, 1.5)
	m2 := measure(t, 2.0)

	if math.Abs(float64(m1.fontSize-14.0)) > 0.01 {
		t.Fatalf("1.0x FontSize = %.2f, want 14.0", m1.fontSize)
	}
	if math.Abs(float64(m15.fontSize-21.0)) > 0.01 {
		t.Fatalf("1.5x FontSize = %.2f, want 21.0", m15.fontSize)
	}
	if math.Abs(float64(m2.fontSize-28.0)) > 0.01 {
		t.Fatalf("2.0x FontSize = %.2f, want 28.0", m2.fontSize)
	}

	checkGrowth := func(name string, v1, v15, v2 float32) {
		t.Helper()
		if !(v15 > v1 && v2 > v15) {
			t.Errorf("%s did not grow monotonically with TextScale: 1.0x=%.1f 1.5x=%.1f 2.0x=%.1f", name, v1, v15, v2)
		}
	}
	checkGrowth("SearchField height", m1.searchH, m15.searchH, m2.searchH)
	checkGrowth("view tab height", m1.viewTabH, m15.viewTabH, m2.viewTabH)
	checkGrowth("lang tab height", m1.langTabH, m15.langTabH, m2.langTabH)
	checkGrowth("vertical shelf height", m1.shelfH, m15.shelfH, m2.shelfH)
	checkGrowth("horizontal shelf chip height", m1.narrowChipH, m15.narrowChipH, m2.narrowChipH)
	checkGrowth("chip button height", m1.chipH, m15.chipH, m2.chipH)
	checkGrowth("package card height", m1.pkgCardH, m15.pkgCardH, m2.pkgCardH)
	checkGrowth("empty reset button height", m1.resetBtnH, m15.resetBtnH, m2.resetBtnH)
	checkGrowth("error banner retry button height", m1.errRetryH, m15.errRetryH, m2.errRetryH)
	checkGrowth("error banner copy button height", m1.errCopyH, m15.errCopyH, m2.errCopyH)
	checkGrowth("error banner dismiss button height", m1.errDismissH, m15.errDismissH, m2.errDismissH)
	checkGrowth("detail sheet button height", m1.detailBtnH, m15.detailBtnH, m2.detailBtnH)
	checkGrowth("detail sheet program chip height", m1.detailProgH, m15.detailProgH, m2.detailProgH)
	checkGrowth("detail sheet more programs toggle height", m1.detailMoreH, m15.detailMoreH, m2.detailMoreH)
	checkGrowth("detail sheet source link height", m1.detailSrcLinkH, m15.detailSrcLinkH, m2.detailSrcLinkH)
	checkGrowth("context menu item height", m1.menuItemH, m15.menuItemH, m2.menuItemH)
}

func TestTextScaleCaramelIslandAndTopBarClearance(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{
		{"wide-1280", 1280, 900},
		{"narrow-760", 760, 900},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var prevCompactH, prevExpandedH float32
			for _, scale := range []float32{1.0, 1.5, 2.0} {
				app := mustTestApp(t)
				tt := newTextScaleTester(app, tc.w, tc.h, scale)

				compactH := app.island.Height()
				compactW := app.island.Width()
				if compactW > float32(tc.w)-18 {
					t.Fatalf("scale=%.1f: compact island width %.1f exceeds window %d", scale, compactW, tc.w)
				}
				if prevCompactH > 0 && compactH <= prevCompactH {
					t.Fatalf("scale=%.1f: compact island height %.1f did not grow past %.1f", scale, compactH, prevCompactH)
				}
				prevCompactH = compactH

				// SearchField top edge must clear the compact CaramelIsland bottom (Top=10 + compactH).
				searchBounds := mustFindBounds(t, tt, app.t("search.placeholder", nil))
				islandBottom := float32(10) + compactH
				if searchBounds.Y < islandBottom+4 {
					t.Fatalf("scale=%.1f: search field top %.1f overlaps compact island bottom %.1f",
						scale, searchBounds.Y, islandBottom)
				}

				// Expand CaramelIsland and confirm action buttons fit cleanly inside clipped container.
				if err := tt.Click(app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})); err != nil {
					t.Fatalf("scale=%.1f: click island: %v", scale, err)
				}
				if !app.island.expanded {
					t.Fatalf("scale=%.1f: expected island to expand", scale)
				}
				expandedH := app.island.Height()
				expandedW := app.island.Width()
				if expandedW > float32(tc.w)-18 {
					t.Fatalf("scale=%.1f: expanded island width %.1f exceeds window %d", scale, expandedW, tc.w)
				}
				if prevExpandedH > 0 && expandedH <= prevExpandedH {
					t.Fatalf("scale=%.1f: expanded island height %.1f did not grow past %.1f", scale, expandedH, prevExpandedH)
				}
				prevExpandedH = expandedH

				islandLeft := max(float32(10), (float32(tc.w)-expandedW)*0.5)
				islandRight := islandLeft + expandedW
				expBottom := float32(10) + expandedH
				for _, btnLabel := range []string{
					app.t("island.keepNoticesOpen", nil),
					app.t("island.disableSingleKeyShortcuts", nil),
					app.t("island.refreshNow", nil),
					app.t("island.close", nil),
				} {
					b := mustFindBounds(t, tt, btnLabel)
					if b.X < islandLeft-1 || b.X+b.W > islandRight+1 || b.Y < 10 || b.Y+b.H > expBottom+1 {
						t.Errorf("scale=%.1f: expanded island button %q bounds %+v clipped outside [%.1f..%.1f, 10..%.1f]",
							scale, btnLabel, b, islandLeft, islandRight, expBottom)
					}
				}
			}
		})
	}

	t.Run("expanded-island-error-and-translate-controls-scale-monotonically", func(t *testing.T) {
		type islMetrics struct {
			width            float32
			height           float32
			copyErrH         float32
			dismissErrH      float32
			keepNoticesH     float32
			disableShortcutH float32
			retryTranslateH  float32
			dismissNoticeH   float32
		}
		measureIsland := func(scale float32) islMetrics {
			app := mustTestApp(t)
			tt := newTextScaleTester(app, 1280, 900, scale)
			app.refreshErr = "exit status 1: error in flake.nix"
			app.translateErr = "translation service offline"
			tt.Frame()
			errIslandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname}) + " — " + app.t("island.refreshFailed", nil)
			if err := tt.Click(errIslandLabel); err != nil {
				t.Fatalf("scale=%.1f: click island: %v", scale, err)
			}
			assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("island-err-%.1fx", scale))
			m := islMetrics{
				width:            app.island.Width(),
				height:           app.island.Height(),
				copyErrH:         mustFindBounds(t, tt, app.t("island.copyError", nil)).H,
				dismissErrH:      mustFindBounds(t, tt, app.t("island.dismiss", nil)).H,
				keepNoticesH:     mustFindBounds(t, tt, app.t("island.keepNoticesOpen", nil)).H,
				disableShortcutH: mustFindBounds(t, tt, app.t("island.disableSingleKeyShortcuts", nil)).H,
				retryTranslateH:  mustFindBounds(t, tt, app.t("island.retryTranslate", nil)).H,
			}

			// Switch to notice row to measure isl-dismiss-notice scaling.
			app.refreshErr = ""
			app.island.noticeText = "Copied git"
			tt.Frame()
			m.dismissNoticeH = mustFindBounds(t, tt, app.t("island.dismiss", nil)).H
			return m
		}

		m1 := measureIsland(1.0)
		m15 := measureIsland(1.5)
		m2 := measureIsland(2.0)

		checkGrowth := func(name string, v1, v15, v2 float32) {
			t.Helper()
			if !(v15 > v1 && v2 > v15) {
				t.Errorf("%s did not grow monotonically: 1.0x=%.1f 1.5x=%.1f 2.0x=%.1f", name, v1, v15, v2)
			}
		}
		checkGrowth("expanded island width with error", m1.width, m15.width, m2.width)
		checkGrowth("expanded island height with error", m1.height, m15.height, m2.height)
		checkGrowth("isl-copy-err height", m1.copyErrH, m15.copyErrH, m2.copyErrH)
		checkGrowth("isl-dismiss-err height", m1.dismissErrH, m15.dismissErrH, m2.dismissErrH)
		checkGrowth("isl-dismiss-notice height", m1.dismissNoticeH, m15.dismissNoticeH, m2.dismissNoticeH)
		checkGrowth("isl-keep-notices height", m1.keepNoticesH, m15.keepNoticesH, m2.keepNoticesH)
		checkGrowth("isl-disable-single-key-shortcuts height", m1.disableShortcutH, m15.disableShortcutH, m2.disableShortcutH)
		checkGrowth("isl-retry-translate height", m1.retryTranslateH, m15.retryTranslateH, m2.retryTranslateH)
	})

	t.Run("short-viewport-2x-clamps-and-scrolls-expanded-island", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newTextScaleTester(app, 1280, 560, 2.0)
		app.refreshErr = "exit status 1: error in flake.nix"
		app.translateErr = "translation service offline"
		tt.Frame()
		errIslandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname}) + " — " + app.t("island.refreshFailed", nil)
		if err := tt.Click(errIslandLabel); err != nil {
			t.Fatalf("click island: %v", err)
		}
		// Height must be clamped to winHeight - 32 = 528.
		if got := app.island.Height(); math.Abs(float64(got-528)) > 1.5 {
			t.Fatalf("expected clamped expanded island height ~528 on 560px window, got %.1f", got)
		}
		// Footer controls remain present in the accessibility tree inside the scroll container.
		for _, label := range []string{
			app.t("island.retryRefresh", nil),
			app.t("island.retryTranslate", nil),
			app.t("island.close", nil),
		} {
			mustFindBounds(t, tt, label)
		}
	})
}

func TestTextScaleDynamicPreferenceUpdate(t *testing.T) {
	app := mustTestApp(t)
	tt := newTextScaleTester(app, 1280, 900, 1.0)

	theme1 := app.cachedTheme
	if math.Abs(float64(theme1.FontSize-14.0)) > 0.01 {
		t.Fatalf("initial FontSize = %.2f, want 14.0", theme1.FontSize)
	}
	compactH1 := app.island.Height()
	searchH1 := mustFindBounds(t, tt, app.t("search.placeholder", nil)).H

	// Dynamically switch to 2.0x without restarting the app.
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 2.0})
	if app.cachedTheme == theme1 {
		t.Fatalf("expected cachedTheme to rebuild on TextScale change")
	}
	if math.Abs(float64(app.cachedTheme.FontSize-28.0)) > 0.01 {
		t.Fatalf("2.0x FontSize = %.2f, want 28.0", app.cachedTheme.FontSize)
	}
	if app.island.Height() <= compactH1 {
		t.Fatalf("expected compact island height to grow after dynamic TextScale=2.0: before=%.1f after=%.1f",
			compactH1, app.island.Height())
	}
	searchH2 := mustFindBounds(t, tt, app.t("search.placeholder", nil)).H
	if searchH2 <= searchH1 {
		t.Fatalf("expected SearchField height to grow after dynamic TextScale=2.0: before=%.1f after=%.1f",
			searchH1, searchH2)
	}

	// Expand island at 2.0x, then dynamically scale down to 1.5x while expanded.
	if err := tt.Click(app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})); err != nil {
		t.Fatalf("click island: %v", err)
	}
	expH2 := app.island.Height()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.5})
	if !app.island.expanded {
		t.Fatalf("expected island to stay expanded across TextScale change")
	}
	if math.Abs(float64(app.cachedTheme.FontSize-21.0)) > 0.01 {
		t.Fatalf("1.5x FontSize = %.2f, want 21.0", app.cachedTheme.FontSize)
	}
	if app.island.Height() >= expH2 || math.Abs(float64(app.island.Height())-islandExpandedBaseHeight*1.5) > 2 {
		t.Fatalf("expected expanded island height ~%.0f at 1.5x (was %.1f at 2.0x), got %.1f",
			islandExpandedBaseHeight*1.5, expH2, app.island.Height())
	}

	// Dynamic TextScale update while expanded with an active error recomputes both width and height immediately.
	app.refreshErr = "exit status 1: dynamic scale error"
	tt.Frame()
	errW15, errH15 := app.island.Width(), app.island.Height()
	tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 2.0})
	if app.island.Width() <= errW15 || app.island.Height() <= errH15 {
		t.Fatalf("expected dynamic TextScale 1.5x->2.0x with active error to grow both W and H: before=(%.1f,%.1f) after=(%.1f,%.1f)",
			errW15, errH15, app.island.Width(), app.island.Height())
	}
}

func TestDisableSingleKeyShortcutsIslandToggleAndPersistence(t *testing.T) {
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
	app := newOverviewApp(snap, tr, "", time.Time{}, false, true)
	app.syncLocaleFunc = nil // avoid mutating global MyGo locale in test
	t.Cleanup(app.icons.Close)

	tt := newTextScaleTester(app, 1280, 900, 1.0)
	islandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
	shortcutsLabel := app.t("island.disableSingleKeyShortcuts", nil)

	if err := tt.Click(islandLabel); err != nil {
		t.Fatalf("click island: %v", err)
	}

	toggleChecked := func() bool {
		t.Helper()
		info, ok := tt.Access(shortcutsLabel)
		if !ok {
			t.Fatalf("toggle %q not found in access tree", shortcutsLabel)
		}
		return info.Checked
	}

	if toggleChecked() {
		t.Fatalf("expected initial toggle Checked=false, got true")
	}

	if err := tt.Click(shortcutsLabel); err != nil {
		t.Fatalf("click toggle: %v", err)
	}
	if !app.disableSingleKeyShortcuts {
		t.Fatalf("expected app.disableSingleKeyShortcuts=true after click")
	}
	if !toggleChecked() {
		t.Fatalf("expected toggle Checked=true after click, got false")
	}

	// Verify persisted to prefs.json.
	saved := loadPrefs()
	if !saved.DisableSingleKeyShortcuts {
		t.Fatalf("expected DisableSingleKeyShortcuts=true persisted in prefs.json, got %+v", saved)
	}

	// Verify toggle renders without clipping or horizontal overflow across 1.0x, 1.5x, 2.0x.
	for _, scale := range []float32{1.0, 1.5, 2.0} {
		tt.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: scale})
		assertNoHorizontalOverflow(t, tt, 1280, fmt.Sprintf("shortcuts-toggle-%.1fx", scale))
		b := mustFindBounds(t, tt, shortcutsLabel)
		islandW := app.island.Width()
		islandH := app.island.Height()
		islandLeft := max(float32(10), (1280-islandW)*0.5)
		if b.X < islandLeft-1 || b.X+b.W > islandLeft+islandW+1 || b.Y < 10 || b.Y+b.H > 10+islandH+1 {
			t.Errorf("scale=%.1f: toggle bounds %+v clipped outside island [%.1f..%.1f, 10..%.1f]",
				scale, b, islandLeft, islandLeft+islandW, 10+islandH)
		}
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
		errIslandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname}) + " — " + app.t("island.refreshFailed", nil)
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
		busyLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname}) + " — " + app.t("toolbar.refreshing", nil)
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

func TestIsSafeDesktopID(t *testing.T) {
	tests := []struct {
		raw  string
		want bool
	}{
		{raw: "librewolf.desktop", want: true},
		{raw: "org.pwmt.zathura.desktop", want: true},
		{raw: "com.mitchellh.ghostty.desktop", want: true},
		{raw: "  librewolf.desktop  ", want: true},
		{raw: "librewolf", want: true},
		{raw: "", want: false},
		{raw: "   ", want: false},
		{raw: ".", want: false},
		{raw: "..", want: false},
		{raw: "../librewolf.desktop", want: false},
		{raw: "foo..bar.desktop", want: false},
		{raw: "share/applications/librewolf.desktop", want: false},
		{raw: "/usr/share/applications/librewolf.desktop", want: false},
		{raw: `foo\bar.desktop`, want: false},
		{raw: "--version", want: false},
		{raw: "-h", want: false},
		{raw: "app\nname.desktop", want: false},
		{raw: "app\x00.desktop", want: false},
		{raw: "app\x7f.desktop", want: false},
	}

	for _, tc := range tests {
		if got := isSafeDesktopID(tc.raw); got != tc.want {
			t.Errorf("isSafeDesktopID(%q) = %v, want %v", tc.raw, got, tc.want)
		}
	}
}

func TestDesktopEntryLaunchDetailSheetAndContextMenu(t *testing.T) {
	strPtr := func(s string) *string { return &s }

	launchablePkg := Package{
		Pname:       "librewolf",
		Version:     strPtr("162.0-1"),
		Description: strPtr("Fork of Firefox, focused on privacy, security and freedom"),
		Homepage:    strPtr("https://librewolf.net/"),
		License:     []string{"mpl20"},
		Section:     "desktop",
		Module:      strPtr("modules/desktop/apps.nix"),
		DesktopID:   strPtr("librewolf.desktop"),
	}
	nonDesktopPkg := Package{
		Pname:       "ripgrep",
		Version:     strPtr("14.1.1"),
		Description: strPtr("Fast line-oriented search tool"),
		Homepage:    strPtr("https://github.com/BurntSushi/ripgrep"),
		Section:     "shell",
	}
	invalidDesktopPkg := Package{
		Pname:       "malformed-app",
		Version:     strPtr("1.0.0"),
		Description: strPtr("Package with invalid desktop ID"),
		Homepage:    strPtr("https://example.com"),
		Section:     "desktop",
		DesktopID:   strPtr("../evil.desktop"),
	}

	t.Run("detail-sheet-launch-and-failure", func(t *testing.T) {
		app := mustTestApp(t)
		app.setLocale("en")
		var launched []string
		var launchErr error
		app.launchFunc = func(id string) error {
			launched = append(launched, id)
			return launchErr
		}
		tt := newReducedMotionTester(app, 1280, 900)

		pkg := launchablePkg
		app.selectedPkg = &pkg
		app.sheetOpenAt = tt.Now()
		tt.Frame()

		openAppLabel := app.t("detail.openApp", nil)
		openHPLabel := app.t("detail.openHomepage", nil)
		if !tt.HasText(openAppLabel) || !tt.HasText(openHPLabel) {
			t.Fatalf("expected both %q and %q in detail sheet", openAppLabel, openHPLabel)
		}
		cur, ok := focusedAccessNode(tt)
		if !ok || cur.Name != openAppLabel {
			t.Fatalf("expected detail sheet AutoFocus on %q, got ok=%v name=%q", openAppLabel, ok, cur.Name)
		}

		// Successful launch invokes launchFunc and flashes island.launched.
		if err := tt.Click(openAppLabel); err != nil {
			t.Fatalf("click %q: %v", openAppLabel, err)
		}
		if len(launched) != 1 || launched[0] != "librewolf.desktop" {
			t.Fatalf("expected launchFunc called with librewolf.desktop, got %v", launched)
		}
		wantSuccess := app.t("island.launched", map[string]any{"text": pkg.Pname})
		if app.island.noticeText != wantSuccess {
			t.Fatalf("expected island notice %q, got %q", wantSuccess, app.island.noticeText)
		}

		// Launch failure flashes island.launchFailed.
		launchErr = errors.New("gtk-launch not found")
		if err := tt.Click(openAppLabel); err != nil {
			t.Fatalf("click %q on error: %v", openAppLabel, err)
		}
		wantFail := app.t("island.launchFailed", map[string]any{"text": pkg.Pname})
		if app.island.noticeText != wantFail {
			t.Fatalf("expected island error notice %q, got %q", wantFail, app.island.noticeText)
		}
	})

	t.Run("detail-sheet-hidden-for-non-desktop-and-invalid-id", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			pkg  Package
		}{
			{"nil-desktop-id", nonDesktopPkg},
			{"invalid-desktop-id", invalidDesktopPkg},
		} {
			t.Run(tc.name, func(t *testing.T) {
				app := mustTestApp(t)
				app.setLocale("en")
				called := false
				app.launchFunc = func(string) error {
					called = true
					return nil
				}
				tt := newReducedMotionTester(app, 1280, 900)

				pkg := tc.pkg
				app.selectedPkg = &pkg
				app.sheetOpenAt = tt.Now()
				tt.Frame()

				openAppLabel := app.t("detail.openApp", nil)
				openHPLabel := app.t("detail.openHomepage", nil)
				if tt.HasText(openAppLabel) {
					t.Fatalf("unexpected %q button for %s", openAppLabel, tc.name)
				}
				cur, ok := focusedAccessNode(tt)
				if !ok || cur.Name != openHPLabel {
					t.Fatalf("expected AutoFocus on %q, got ok=%v name=%q", openHPLabel, ok, cur.Name)
				}
				if called {
					t.Fatalf("launchFunc should not be called for %s", tc.name)
				}
			})
		}
	})

	t.Run("context-menu-launch-visibility-and-invocation", func(t *testing.T) {
		app := mustTestApp(t)
		app.setLocale("en")
		var launched []string
		app.launchFunc = func(id string) error {
			launched = append(launched, id)
			return nil
		}
		tt := newReducedMotionTester(app, 1280, 900)

		// Launchable package shows leading Open app item.
		pkg := launchablePkg
		app.menuPkg = &pkg
		app.menuOpenAt = tt.Now()
		app.menuX, app.menuY = 400, 300
		tt.Frame()

		menuOpenApp := app.t("menu.openApp", nil)
		cur, ok := focusedAccessNode(tt)
		if !ok || cur.Name != menuOpenApp {
			t.Fatalf("expected initial context menu focus on %q, got ok=%v name=%q", menuOpenApp, ok, cur.Name)
		}
		if err := tt.Click(menuOpenApp); err != nil {
			t.Fatalf("click context menu %q: %v", menuOpenApp, err)
		}
		if app.menuPkg != nil {
			t.Fatalf("expected context menu closed after launch click")
		}
		if len(launched) != 1 || launched[0] != "librewolf.desktop" {
			t.Fatalf("expected launchFunc called with librewolf.desktop, got %v", launched)
		}

		// Non-desktop and invalid-ID packages omit Open app in context menu.
		for _, p := range []Package{nonDesktopPkg, invalidDesktopPkg} {
			curPkg := p
			app.menuPkg = &curPkg
			app.menuOpenAt = tt.Now()
			app.menuX, app.menuY = 400, 300
			tt.Frame()
			if tt.HasText(menuOpenApp) {
				t.Fatalf("unexpected %q context menu item for %q", menuOpenApp, curPkg.Pname)
			}
			cur, ok = focusedAccessNode(tt)
			copyLabel := app.t("menu.copyName", nil)
			if !ok || cur.Name != copyLabel {
				t.Fatalf("expected initial focus on %q for %q, got ok=%v name=%q", copyLabel, curPkg.Pname, ok, cur.Name)
			}
		}
	})

	t.Run("detail-sheet-zero-horizontal-overflow-narrow-widths", func(t *testing.T) {
		for _, locale := range []string{"en", "zh"} {
			for _, w := range []int{760, 480} {
				name := fmt.Sprintf("%s-%d", locale, w)
				t.Run(name, func(t *testing.T) {
					app := mustTestApp(t)
					app.setLocale(locale)
					tt := newReducedMotionTester(app, w, 900)

					pkg := launchablePkg
					app.selectedPkg = &pkg
					app.sheetOpenAt = tt.Now()
					tt.Frame()

					for _, a := range tt.AccessAll() {
						if a.Bounds.W <= 0 || a.Bounds.H <= 0 {
							continue
						}
						if a.Bounds.X+a.Bounds.W > float32(w)+2 {
							t.Errorf("%s: element %q overflows right edge: x=%.1f w=%.1f (win=%d)",
								name, a.Name, a.Bounds.X, a.Bounds.W, w)
						}
					}
				})
			}
		}
	})
}

func TestLaunchDesktopAppExec(t *testing.T) {
	base := t.TempDir()
	fakeBin := filepath.Join(base, "bin")
	if err := os.MkdirAll(fakeBin, 0o755); err != nil {
		t.Fatalf("mkdir fake bin: %v", err)
	}
	marker := filepath.Join(base, "launched-id.txt")
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s' \"$1\" > %q\n", marker)
	if err := os.WriteFile(filepath.Join(fakeBin, "gtk-launch"), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake gtk-launch: %v", err)
	}

	t.Setenv("PATH", fakeBin)
	if err := launchDesktopApp("librewolf.desktop"); err != nil {
		t.Fatalf("launchDesktopApp: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		raw, err := os.ReadFile(marker)
		if err == nil && string(raw) == "librewolf.desktop" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("fake gtk-launch did not record desktop ID (err=%v content=%q)", err, string(raw))
		}
		time.Sleep(10 * time.Millisecond)
	}

	// Missing gtk-launch binary returns an error.
	t.Setenv("PATH", t.TempDir())
	if err := launchDesktopApp("librewolf.desktop"); err == nil {
		t.Fatalf("expected error when gtk-launch is missing from PATH")
	}
}

func TestFilteredSectionsAndOverviewRowsCache(t *testing.T) {
	app := mustTestApp(t)

	secs1, shown1 := app.filteredSections()
	if shown1 == 0 || len(secs1) == 0 {
		t.Fatalf("expected non-empty filteredSections, got len=%d shown=%d", len(secs1), shown1)
	}
	secs2, shown2 := app.filteredSections()
	if shown2 != shown1 || &secs1[0] != &secs2[0] {
		t.Fatalf("expected filteredSections cache reuse on identical filter state")
	}

	// Mutating each filter field must invalidate filteredSections cache.
	app.query = app.snap.Sections[0].Items[0].Pname
	secsQ, _ := app.filteredSections()
	if len(secsQ) == 0 || &secsQ[0] == &secs1[0] {
		t.Fatalf("expected query change to invalidate filteredSections cache")
	}

	app.query = ""
	app.sectionID = app.snap.Sections[0].ID
	secsSec, _ := app.filteredSections()
	if len(secsSec) != 1 || secsSec[0].ID != app.sectionID {
		t.Fatalf("expected sectionID filter to invalidate cache and return section %q, got %v", app.sectionID, secsSec)
	}

	app.sectionID = ""
	app.localOnly = true
	secsLocal, _ := app.filteredSections()
	if len(secsLocal) > 0 && &secsLocal[0] == &secs1[0] {
		t.Fatalf("expected localOnly change to invalidate filteredSections cache")
	}

	app.localOnly = false
	app.sortMode = SortNameDesc
	secsSort, _ := app.filteredSections()
	if len(secsSort) == 0 || &secsSort[0] == &secs1[0] {
		t.Fatalf("expected sortMode change to invalidate filteredSections cache")
	}

	app.sortMode = SortDefault
	app.setLocale("zh")
	secsLocale, _ := app.filteredSections()
	if len(secsLocale) == 0 || &secsLocale[0] == &secs1[0] {
		t.Fatalf("expected locale change to invalidate filteredSections cache")
	}

	// Empty-result overviewRows (shown == 0) must reuse cached slice on repeated calls.
	app.query = "__no_such_package_xyz_999__"
	empty1 := app.overviewRows(3)
	if len(empty1) != 3 || empty1[2].kind != overviewRowEmpty {
		t.Fatalf("expected 3 rows ending with overviewRowEmpty, got %+v", empty1)
	}
	empty2 := app.overviewRows(3)
	if &empty1[0] != &empty2[0] {
		t.Fatalf("expected overviewRows cache reuse when shown == 0")
	}
	emptyCols := app.overviewRows(2)
	if &emptyCols[0] == &empty1[0] {
		t.Fatalf("expected cols change to invalidate overviewRows cache when shown == 0")
	}
}

func TestSegmentedSwitchersRenderAndClick(t *testing.T) {
	app := mustTestApp(t)
	tt := newReducedMotionTester(app, 1280, 900)

	// Verify view switcher tablist has no row label, while lang switcher carries lang.label.
	langLabel := app.t("lang.label", nil)
	foundViewTabList := false
	foundLangTabList := false
	for _, node := range tt.AccessAll() {
		if node.Role != ui.RoleTabList {
			continue
		}
		if node.Name == "" {
			foundViewTabList = true
		} else if node.Name == langLabel {
			foundLangTabList = true
		}
	}
	if !foundViewTabList {
		t.Fatalf("expected unlabeled RoleTabList for view switcher")
	}
	if !foundLangTabList {
		t.Fatalf("expected RoleTabList labeled %q for language switcher", langLabel)
	}

	// Clicking Settings switches viewMode and resets scroll; clicking Installed switches back.
	app.mainScroll.Y = 120
	if err := tt.Click(app.t("nav.settings", nil)); err != nil {
		t.Fatalf("click settings tab: %v", err)
	}
	if app.viewMode != viewSettings {
		t.Fatalf("expected viewMode=viewSettings after clicking settings tab, got %v", app.viewMode)
	}
	if app.mainScroll.Y != 0 {
		t.Fatalf("expected mainScroll.Y reset to 0 on view switch, got %.1f", app.mainScroll.Y)
	}
	if err := tt.Click(app.t("nav.installed", nil)); err != nil {
		t.Fatalf("click installed tab: %v", err)
	}
	if app.viewMode != viewOverview {
		t.Fatalf("expected viewMode=viewOverview after clicking installed tab, got %v", app.viewMode)
	}

	// Clicking the non-active language tab switches locale.
	var targetCode, targetName string
	for _, l := range app.tr.Languages() {
		if l.Code != app.locale {
			targetCode, targetName = l.Code, l.Name
			break
		}
	}
	if targetCode == "" {
		t.Fatalf("expected at least two languages in translator")
	}
	if err := tt.Click(targetName); err != nil {
		t.Fatalf("click language tab %q: %v", targetName, err)
	}
	if app.locale != targetCode {
		t.Fatalf("expected locale %q after clicking %q, got %q", targetCode, targetName, app.locale)
	}
}

func TestSearchRelevanceRankingAndQuerySyntax(t *testing.T) {
	app := mustTestApp(t)
	app.setLocale("en")

	// Exact match "go" ranks first across all sections.
	app.query = "go"
	secs, shown := app.filteredSections()
	if shown == 0 || len(secs) == 0 || secs[0].Items[0].Pname != "go" {
		got := "<none>"
		if len(secs) > 0 && len(secs[0].Items) > 0 {
			got = secs[0].Items[0].Pname
		}
		t.Fatalf("query 'go': expected 'go' ranked first, got %q (shown=%d)", got, shown)
	}
	if secs[0].ID != "dev" {
		t.Fatalf("query 'go': expected section 'dev' promoted to top, got %q", secs[0].ID)
	}

	// Exact match "git" ranks first across all sections.
	app.query = "git"
	secs, _ = app.filteredSections()
	if len(secs) == 0 || secs[0].Items[0].Pname != "git" {
		got := "<none>"
		if len(secs) > 0 && len(secs[0].Items) > 0 {
			got = secs[0].Items[0].Pname
		}
		t.Fatalf("query 'git': expected 'git' ranked first, got %q", got)
	}

	// Query "nix" strips .nix module suffixes and ranks nixfmt above unrelated hits.
	app.query = "nix"
	secs, shown = app.filteredSections()
	if shown == 0 {
		t.Fatalf("query 'nix': expected matches")
	}
	if shown > 40 {
		t.Fatalf("query 'nix': expected .nix module suffix stripping to avoid matching all packages, got %d matches", shown)
	}
	nixfmtIdx := -1
	idx := 0
	for _, s := range secs {
		for _, p := range s.Items {
			if p.Pname == "nixfmt" {
				nixfmtIdx = idx
				break
			}
			idx++
		}
		if nixfmtIdx >= 0 {
			break
		}
	}
	if nixfmtIdx < 0 || nixfmtIdx > 5 {
		t.Fatalf("query 'nix': expected nixfmt near the top (<=5), got rank %d", nixfmtIdx)
	}

	// Underscore / dash normalization: ungoogled_chromium matches ungoogled-chromium.
	app.query = "ungoogled_chromium"
	secs, shown = app.filteredSections()
	if shown == 0 || secs[0].Items[0].Pname != "ungoogled-chromium" {
		t.Fatalf("query 'ungoogled_chromium': expected ungoogled-chromium match, got shown=%d", shown)
	}

	// -term negation: "git -bat" excludes bat while keeping git.
	app.query = "git -bat"
	secs, shown = app.filteredSections()
	if shown == 0 {
		t.Fatalf("query 'git -bat': expected matches")
	}
	foundGit := false
	for _, s := range secs {
		for _, p := range s.Items {
			if p.Pname == "bat" {
				t.Fatalf("query 'git -bat': expected 'bat' to be excluded")
			}
			if p.Pname == "git" {
				foundGit = true
			}
		}
	}
	if !foundGit {
		t.Fatalf("query 'git -bat': expected 'git' to remain present")
	}

	// Bare "-" token is ignored.
	app.query = "git -"
	secs, _ = app.filteredSections()
	if len(secs) == 0 || secs[0].Items[0].Pname != "git" {
		t.Fatalf("query 'git -': expected bare '-' to be ignored and 'git' ranked first")
	}

	// Dynamic Sort: Relevance label in en and zh.
	for _, tc := range []struct {
		locale      string
		wantDefault string
		wantRel     string
	}{
		{"en", "Sort: Default", "Sort: Relevance"},
		{"zh", "排序：默认", "排序：相关度"},
	} {
		app.setLocale(tc.locale)
		app.sortMode = SortDefault
		app.query = ""
		if got := app.sortLabel(); got != tc.wantDefault {
			t.Errorf("locale %s empty query sortLabel = %q, want %q", tc.locale, got, tc.wantDefault)
		}
		app.query = "go"
		if got := app.sortLabel(); got != tc.wantRel {
			t.Errorf("locale %s active query sortLabel = %q, want %q", tc.locale, got, tc.wantRel)
		}
	}
}

func TestSystemPackagesScopeFilterAndDeduplication(t *testing.T) {
	app := mustTestApp(t)
	app.setLocale("en")

	// Verify all required system packages exist with valid scope/section/module and no duplicate pnames.
	seen := make(map[string]Package)
	for _, sec := range app.snap.Sections {
		for _, pkg := range sec.Items {
			if _, dup := seen[pkg.Pname]; dup {
				t.Fatalf("duplicate package pname %q in snapshot.json", pkg.Pname)
			}
			seen[pkg.Pname] = pkg
		}
	}
	for _, name := range []string{"curl", "wget", "appimage-run", "nh", "docker", "steam", "gamescope", "gamemode"} {
		pkg, ok := seen[name]
		if !ok {
			t.Fatalf("expected system package %q in snapshot.json", name)
		}
		sc := effectiveScope(pkg)
		if sc != scopeSystem && sc != scopeBoth {
			t.Errorf("package %q: scope = %q, want system or both", name, sc)
		}
		if pkg.Section == "" || strVal(pkg.Module) == "" {
			t.Errorf("package %q: expected non-empty section and module, got section=%q module=%q", name, pkg.Section, strVal(pkg.Module))
		}
	}

	// Backward compatibility: empty Scope defaults to "home".
	if got := effectiveScope(Package{Pname: "legacy"}); got != scopeHome {
		t.Fatalf("effectiveScope(empty) = %q, want %q", got, scopeHome)
	}

	// Filtering by User and System updates visible cards and scenario counts accurately.
	allTotal, _ := app.scenarioPkgCounts()
	app.setScopeFilter(scopeSystem)
	sysTotal, sysCounts := app.scenarioPkgCounts()
	sysSecs, sysShown := app.filteredSections()
	if sysTotal == 0 || sysTotal != sysShown || sysTotal >= allTotal {
		t.Fatalf("system filter counts mismatch: sysTotal=%d sysShown=%d allTotal=%d", sysTotal, sysShown, allTotal)
	}
	for _, sec := range sysSecs {
		if sysCounts[sec.ID] != len(sec.Items) {
			t.Errorf("section %q: count=%d != items=%d", sec.ID, sysCounts[sec.ID], len(sec.Items))
		}
		for _, pkg := range sec.Items {
			sc := effectiveScope(pkg)
			if sc != scopeSystem && sc != scopeBoth {
				t.Errorf("system filter included non-system package %q (scope=%q)", pkg.Pname, sc)
			}
		}
	}

	// Overlapping package (e.g. fish with scope "both") appears in both User and System filters.
	if fishPkg, ok := seen["fish"]; ok && effectiveScope(fishPkg) == scopeBoth {
		app.setScopeFilter(scopeHome)
		if !app.matchesPkg(fishPkg) {
			t.Errorf("expected 'both'-scoped fish to match User filter")
		}
		app.setScopeFilter(scopeSystem)
		if !app.matchesPkg(fishPkg) {
			t.Errorf("expected 'both'-scoped fish to match System filter")
		}
	}

	// UI check: System badge on system card and Install scope row in detail sheet.
	app.resetFilters()
	app.query = "steam"
	tt := newReducedMotionTester(app, 1280, 900)
	if !tt.HasText(app.t("card.scopeSystem", nil)) {
		t.Fatalf("expected System scope badge on steam card")
	}
	if err := tt.Click("steam"); err != nil {
		t.Fatalf("click steam card: %v", err)
	}
	if !tt.HasText(app.t("detail.installScope", nil)) || !tt.HasText(app.t("detail.scopeSystem", nil)) {
		t.Fatalf("expected Install scope row with System (NixOS) in steam detail sheet")
	}
}

func TestSettingsOptionMetaSearchCopyAndSheet(t *testing.T) {
	canonicalQueries := []struct {
		query     string
		wantPanel string
	}{
		{"services.pipewire", "media"},
		{"services.pipewire.enable", "media"},
		{"boot.loader", "core"},
		{"boot.loader.systemd-boot.enable", "core"},
		{"virtualisation.docker", "ai"},
		{"programs.steam", "gaming"},
		{"system.etc.overlay", "core"},
		{"home.sessionVariables", "desktop"},
		{"programs.fish.enable", "fish"},
		{"services.openssh.enable", "network"},
	}

	for _, loc := range []string{"en", "zh"} {
		t.Run("search-"+loc, func(t *testing.T) {
			app := mustTestApp(t)
			app.setLocale(loc)
			app.viewMode = viewSettings
			for _, tc := range canonicalQueries {
				app.query = tc.query
				panels := app.filteredSettingsPanels()
				found := false
				for _, pan := range panels {
					if pan.Key == tc.wantPanel {
						found = true
						break
					}
				}
				if !found {
					t.Errorf("locale %s: query %q did not match expected panel %q (got %d panels)", loc, tc.query, tc.wantPanel, len(panels))
				}
			}
		})
	}

	// Freeform settings composition (ghostty.font-size -> programs.ghostty.settings.font-size).
	app := mustTestApp(t)
	app.setLocale("en")
	app.viewMode = viewSettings
	app.query = "programs.ghostty.settings.font-size"
	panels := app.filteredSettingsPanels()
	if len(panels) != 1 || panels[0].Key != "ghostty" {
		t.Fatalf("expected freeform ghostty.font-size query to match ghostty panel, got %d panels", len(panels))
	}
	if panels[0].Rows[0].optionPath != "programs.ghostty.settings.font-size" || panels[0].Rows[0].scope != "home-manager" {
		t.Fatalf("unexpected composed optionMeta: path=%q scope=%q", panels[0].Rows[0].optionPath, panels[0].Rows[0].scope)
	}

	// Clicking option path chip copies canonical path, and Inspect opens Option Detail Sheet.
	app.query = "services.pipewire.enable"
	tt := newReducedMotionTester(app, 1280, 900)
	if err := tt.Click("services.pipewire.enable"); err != nil {
		t.Fatalf("click option path chip: %v", err)
	}
	if got := tt.Clipboard(); got != "services.pipewire.enable" {
		t.Fatalf("clipboard after path chip click = %q, want %q", got, "services.pipewire.enable")
	}

	inspectLabel := app.t("settings.inspectOptionLabel", map[string]any{"path": "services.pipewire.enable"})
	if err := tt.Click(inspectLabel); err != nil {
		t.Fatalf("click inspect button: %v", err)
	}
	if app.selectedOption == nil || app.selectedOption.optionPath != "services.pipewire.enable" {
		t.Fatalf("expected Option Detail Sheet open for services.pipewire.enable, got %+v", app.selectedOption)
	}
	for _, wantText := range []string{
		app.t("settings.optionType", nil),
		app.t("settings.optionDefault", nil),
		app.t("settings.optionCurrent", nil),
		app.t("settings.copySnippet", nil),
	} {
		if !tt.HasText(wantText) {
			t.Errorf("Option Detail Sheet missing expected text %q", wantText)
		}
	}

	// Copy snippet button copies configuration.nix assignment.
	if err := tt.Click(app.t("settings.copySnippet", nil)); err != nil {
		t.Fatalf("click copy snippet: %v", err)
	}
	if !strings.Contains(tt.Clipboard(), "services.pipewire.enable = true;") {
		t.Fatalf("unexpected copied snippet: %q", tt.Clipboard())
	}

	// Escape closes Option Detail Sheet and restores focus.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.selectedOption != nil {
		t.Fatalf("expected Escape to close Option Detail Sheet")
	}
}

func TestClickableModuleLinksAndViewInSettings(t *testing.T) {
	// Build a hermetic repoRoot fixture so the test passes both locally and in
	// isolated Nix build sandboxes where only pkgs/overview is unpacked.
	repoRoot := t.TempDir()
	for _, rel := range []string{
		filepath.Join("modules", "shell", "ghostty.nix"),
		filepath.Join("modules", "desktop", "noctalia", "default.nix"),
		filepath.Join("modules", "desktop", "umbriel", "default.nix"),
		filepath.Join("modules", "core", "default.nix"),
	} {
		full := filepath.Join(repoRoot, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", rel, err)
		}
		if err := os.WriteFile(full, []byte("{}\n"), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(repoRoot, "modules", "plain"), 0o755); err != nil {
		t.Fatalf("mkdir plain dir: %v", err)
	}

	// 1. Unit test localModulePath for files, default.nix directories, plain dirs, and traversal rejection.
	absFile, dispFile, ok := localModulePath(repoRoot, "modules/shell/ghostty.nix")
	if !ok || dispFile != "modules/shell/ghostty.nix" || !strings.HasSuffix(absFile, filepath.Join("modules", "shell", "ghostty.nix")) {
		t.Fatalf("localModulePath file: ok=%v disp=%q abs=%q", ok, dispFile, absFile)
	}
	absDir, dispDir, ok := localModulePath(repoRoot, "modules/desktop/noctalia")
	if !ok || dispDir != "modules/desktop/noctalia/default.nix" || !strings.HasSuffix(absDir, filepath.Join("modules", "desktop", "noctalia", "default.nix")) {
		t.Fatalf("localModulePath default.nix dir: ok=%v disp=%q abs=%q", ok, dispDir, absDir)
	}
	absUmbriel, dispUmbriel, ok := localModulePath(repoRoot, "modules/desktop/umbriel")
	if !ok || dispUmbriel != "modules/desktop/umbriel/default.nix" || !strings.HasSuffix(absUmbriel, filepath.Join("modules", "desktop", "umbriel", "default.nix")) {
		t.Fatalf("localModulePath umbriel dir: ok=%v disp=%q abs=%q", ok, dispUmbriel, absUmbriel)
	}
	absCoreDir, dispCoreDir, ok := localModulePath(repoRoot, "modules/core")
	if !ok || dispCoreDir != "modules/core/default.nix" || !strings.HasSuffix(absCoreDir, filepath.Join("modules", "core", "default.nix")) {
		t.Fatalf("localModulePath modules/core: ok=%v disp=%q abs=%q", ok, dispCoreDir, absCoreDir)
	}
	absPlainDir, dispPlainDir, ok := localModulePath(repoRoot, "modules/plain")
	if !ok || dispPlainDir != "modules/plain" || !strings.HasSuffix(absPlainDir, filepath.Join("modules", "plain")) {
		t.Fatalf("localModulePath plain dir: ok=%v disp=%q abs=%q", ok, dispPlainDir, absPlainDir)
	}
	for _, bad := range []string{"../etc/passwd", "/etc/passwd", "modules/\x00bad.nix", "modules/does-not-exist.nix"} {
		if _, _, ok := localModulePath(repoRoot, bad); ok {
			t.Errorf("localModulePath(%q) unexpectedly succeeded", bad)
		}
	}

	// 2. Fallback to clipboard copy when repoRoot is empty.
	app := mustTestApp(t)
	app.setLocale("en")
	app.repoRoot = ""
	app.query = "ghostty"
	tt := newReducedMotionTester(app, 1280, 900)
	if err := tt.Click("ghostty"); err != nil {
		t.Fatalf("click ghostty card: %v", err)
	}
	if err := tt.Click("modules/shell/ghostty.nix"); err != nil {
		t.Fatalf("click module link without repoRoot: %v", err)
	}
	if got := tt.Clipboard(); got != "modules/shell/ghostty.nix" {
		t.Fatalf("expected clipboard fallback %q, got %q", "modules/shell/ghostty.nix", got)
	}

	// 3. View in Settings jumps directly from ghostty detail sheet to ghostty Settings panel.
	if err := tt.Click(app.t("detail.viewInSettings", nil)); err != nil {
		t.Fatalf("click View in Settings: %v", err)
	}
	if app.selectedPkg != nil {
		t.Fatalf("expected View in Settings to close detail sheet")
	}
	if app.viewMode != viewSettings || app.sectionID != "shell" || app.query != "modules/shell/ghostty.nix" {
		t.Fatalf("unexpected state after View in Settings: view=%v section=%q query=%q", app.viewMode, app.sectionID, app.query)
	}
	panels := app.filteredSettingsPanels()
	if len(panels) != 1 || panels[0].Key != "ghostty" {
		t.Fatalf("expected ghostty panel after View in Settings, got %d panels", len(panels))
	}

	// 4. Clicking Settings panel tag with repoRoot opens local file and flashes opened notice.
	app.repoRoot = repoRoot
	tt.Frame()
	if err := tt.Click("modules/shell/ghostty.nix"); err != nil {
		t.Fatalf("click Settings panel module tag: %v", err)
	}
	wantOpened := app.t("island.opened", map[string]any{"text": "modules/shell/ghostty.nix"})
	if app.island.noticeText != wantOpened {
		t.Fatalf("island notice = %q, want %q", app.island.noticeText, wantOpened)
	}
}

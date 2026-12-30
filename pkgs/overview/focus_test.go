package main

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
)

func focusedAccessNode(tt *ui.Tester) (ui.AccessInfo, bool) {
	for _, a := range tt.AccessAll() {
		if a.Focused {
			return a, true
		}
	}
	return ui.AccessInfo{}, false
}

func isInteractiveRole(r ui.Role) bool {
	switch r {
	case ui.RoleButton, ui.RoleTab, ui.RoleMenuItem, ui.RoleTextField,
		ui.RoleCheckBox, ui.RoleSwitch, ui.RoleRadio, ui.RoleLink,
		ui.RoleComboBox, ui.RoleSlider:
		return true
	default:
		return false
	}
}

func tabUntilFocused(t *testing.T, tt *ui.Tester, wantName string, maxTabs int) ui.AccessInfo {
	t.Helper()
	for i := 0; i < maxTabs; i++ {
		if cur, ok := focusedAccessNode(tt); ok && cur.Name == wantName {
			return cur
		}
		tt.Key(0, ui.KeyTab)
	}
	cur, ok := focusedAccessNode(tt)
	if !ok {
		t.Fatalf("did not reach %q within %d Tab presses (nothing focused)", wantName, maxTabs)
	}
	t.Fatalf("did not reach %q within %d Tab presses (last focused: %q role=%v)", wantName, maxTabs, cur.Name, cur.Role)
	return ui.AccessInfo{}
}

func TestAllInteractiveControlsFocusable(t *testing.T) {
	assertAllInteractiveFocusable := func(t *testing.T, label string, tt *ui.Tester) int {
		t.Helper()
		interactive := 0
		var missing []string
		for _, a := range tt.AccessAll() {
			if !isInteractiveRole(a.Role) {
				continue
			}
			interactive++
			if !a.Focusable {
				missing = append(missing, fmt.Sprintf("%s (role=%v)", a.Name, a.Role))
			}
		}
		if interactive == 0 {
			t.Fatalf("%s: expected interactive controls, found 0", label)
		}
		if len(missing) > 0 {
			t.Fatalf("%s: %d of %d interactive controls missing Focusable=true: %v", label, len(missing), interactive, missing)
		}
		return interactive
	}

	for _, vp := range []struct {
		name string
		w, h int
	}{
		{"wide", 1280, 900},
		{"narrow", 760, 900},
	} {
		t.Run("packages-"+vp.name, func(t *testing.T) {
			app := mustTestApp(t)
			tt := newReducedMotionTester(app, vp.w, vp.h)
			tt.Frame()
			count := assertAllInteractiveFocusable(t, "packages-"+vp.name, tt)
			if vp.name == "wide" && count < 20 {
				t.Fatalf("expected >= 20 interactive controls in wide Packages view, got %d", count)
			}

			// Empty state reset button must also be focusable.
			app.query = "zzzz-no-package-match"
			tt.Frame()
			resetInfo, ok := tt.Access(app.t("empty.reset", nil))
			if !ok || !resetInfo.Focusable {
				t.Fatalf("empty-state reset button missing Focusable=true (ok=%v focusable=%v)", ok, resetInfo.Focusable)
			}
			tabUntilFocused(t, tt, app.t("empty.reset", nil), 30)
			tt.Key(0, ui.KeyEnter)
			if app.query != "" || app.localOnly || app.sectionID != "" {
				t.Fatalf("expected Enter on empty-state reset button to clear filters")
			}
		})

		t.Run("settings-"+vp.name, func(t *testing.T) {
			app := mustTestApp(t)
			app.viewMode = viewSettings
			app.fishCodeOpen = true
			tt := newReducedMotionTester(app, vp.w, vp.h)
			count := assertAllInteractiveFocusable(t, "settings-"+vp.name, tt)
			if count < 20 {
				t.Fatalf("expected >= 20 interactive controls in Settings view, got %d", count)
			}
		})
	}
}

func TestKeyboardTabAndFocusGroupNavigation(t *testing.T) {
	app := mustTestApp(t)
	tt := newReducedMotionTester(app, 1280, 900)

	// 1. View switcher: single Tab stop, horizontal arrows switch focus inside group.
	tt.Key(0, ui.KeyTab)
	cur, ok := focusedAccessNode(tt)
	if !ok || cur.Name != app.t("nav.installed", nil) || !cur.Selected {
		t.Fatalf("expected first Tab stop on selected Installed tab, got ok=%v node=%+v", ok, cur)
	}
	tt.Key(0, ui.KeyRight)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != app.t("nav.settings", nil) {
		t.Fatalf("expected KeyRight in view switcher to focus Settings tab, got ok=%v name=%q", ok, cur.Name)
	}
	tt.Key(0, ui.KeyLeft)
	cur, _ = focusedAccessNode(tt)
	if cur.Name != app.t("nav.installed", nil) {
		t.Fatalf("expected KeyLeft in view switcher to return to Installed tab, got %q", cur.Name)
	}

	// 2. Vertical scenario shelf: next Tab stop, vertical arrows + Home/End move within group, Enter selects.
	tt.Key(0, ui.KeyTab)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != app.t("nav.allSections", nil) || !cur.Selected {
		t.Fatalf("expected Tab to move to vertical scenario shelf All tab, got ok=%v node=%+v", ok, cur)
	}
	tt.Key(0, ui.KeyDown)
	firstSecLabel := app.t("sections."+app.snap.Sections[0].ID, nil)
	cur, _ = focusedAccessNode(tt)
	if cur.Name != firstSecLabel {
		t.Fatalf("expected KeyDown on vertical shelf to focus %q, got %q", firstSecLabel, cur.Name)
	}
	tt.Key(0, ui.KeyEnd)
	lastSecLabel := app.t("sections."+app.snap.Sections[len(app.snap.Sections)-1].ID, nil)
	cur, _ = focusedAccessNode(tt)
	if cur.Name != lastSecLabel {
		t.Fatalf("expected KeyEnd on vertical shelf to focus %q, got %q", lastSecLabel, cur.Name)
	}
	tt.Key(0, ui.KeyHome)
	cur, _ = focusedAccessNode(tt)
	if cur.Name != app.t("nav.allSections", nil) {
		t.Fatalf("expected KeyHome on vertical shelf to focus All, got %q", cur.Name)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if app.sectionID != app.snap.Sections[0].ID {
		t.Fatalf("expected Enter on scenario item to select %q, got %q", app.snap.Sections[0].ID, app.sectionID)
	}
	// Reset back to All for subsequent checks.
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyEnter)
	if app.sectionID != "" {
		t.Fatalf("expected Enter on All to clear sectionID, got %q", app.sectionID)
	}

	// 3. Language switcher: next Tab stop, horizontal arrows move inside group.
	tt.Key(0, ui.KeyTab)
	cur, _ = focusedAccessNode(tt)
	if cur.Role != ui.RoleTab {
		t.Fatalf("expected Tab to reach language switcher tab, got %q role=%v", cur.Name, cur.Role)
	}
	langBefore := cur.Name
	tt.Key(0, ui.KeyRight)
	cur, _ = focusedAccessNode(tt)
	if cur.Name == langBefore {
		t.Fatalf("expected KeyRight in language switcher to move away from %q", langBefore)
	}

	// 4. Theme button -> SearchField -> Local only -> Sort -> Refresh -> Metric tiles -> Package card.
	tabUntilFocused(t, tt, app.themeLabel(), 3)
	searchPlaceholder := app.t("search.placeholder", nil)
	tabUntilFocused(t, tt, searchPlaceholder, 3)

	// Typing in SearchField must not be blocked.
	tt.Type("yazi")
	if app.query != "yazi" {
		t.Fatalf("expected typing in focused SearchField to update query to 'yazi', got %q", app.query)
	}
	app.query = ""
	tt.Frame()

	tabUntilFocused(t, tt, app.t("toolbar.localOnly", nil), 3)
	tabUntilFocused(t, tt, app.sortLabel(), 3)
	tabUntilFocused(t, tt, app.t("toolbar.refresh", nil), 3)

	// Metric tile activation via Space.
	localTileLabel := fmt.Sprintf("%d %s", app.snap.Meta.LocalCount, app.t("tile.local", nil))
	tabUntilFocused(t, tt, localTileLabel, 5)
	tt.Key(0, ui.KeySpace)
	if !app.localOnly {
		t.Fatalf("expected Space on local metric tile to toggle localOnly=true")
	}
	tt.Key(0, ui.KeyEnter)
	if app.localOnly {
		t.Fatalf("expected Enter on local metric tile to toggle localOnly=false")
	}

	// Narrow layout: horizontal scenario shelf is a single Tab stop with Left/Right navigation.
	narrowApp := mustTestApp(t)
	narrowTT := newReducedMotionTester(narrowApp, 760, 900)
	tabUntilFocused(t, narrowTT, narrowApp.t("nav.allSections", nil), 10)
	narrowTT.Key(0, ui.KeyRight)
	cur, _ = focusedAccessNode(narrowTT)
	wantFirst := narrowApp.t("sections."+narrowApp.snap.Sections[0].ID, nil)
	if cur.Name != wantFirst {
		t.Fatalf("narrow horizontal shelf: expected KeyRight to focus %q, got %q", wantFirst, cur.Name)
	}
}

func TestKeyboardContextMenuAndFocusRestoration(t *testing.T) {
	app := mustTestApp(t)
	tt := newReducedMotionTester(app, 1280, 900)

	pkg := app.snap.Sections[0].Items[0]
	cardInfo := tabUntilFocused(t, tt, pkg.Pname, 30)

	// Open context menu via Shift+F10.
	tt.Key(ui.Shift, ui.KeyF10)
	if app.menuPkg == nil || app.menuPkg.Pname != pkg.Pname {
		t.Fatalf("expected Shift+F10 on focused card %q to open context menu, got %+v", pkg.Pname, app.menuPkg)
	}
	wantCenterX := cardInfo.Bounds.X + cardInfo.Bounds.W*0.5
	wantCenterY := cardInfo.Bounds.Y + cardInfo.Bounds.H*0.5
	if app.menuX != wantCenterX || app.menuY != wantCenterY {
		t.Fatalf("expected context menu anchored at card center (%.1f, %.1f), got (%.1f, %.1f)",
			wantCenterX, wantCenterY, app.menuX, app.menuY)
	}

	// First menu item receives initial focus.
	copyNameLabel := app.t("menu.copyName", nil)
	cur, ok := focusedAccessNode(tt)
	if !ok || cur.Name != copyNameLabel {
		t.Fatalf("expected initial context menu focus on %q, got ok=%v name=%q", copyNameLabel, ok, cur.Name)
	}

	// Down/Up arrows navigate menu items.
	tt.Key(0, ui.KeyDown)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name == copyNameLabel || cur.Role != ui.RoleMenuItem {
		t.Fatalf("expected KeyDown in context menu to move to next menu item, got ok=%v node=%+v", ok, cur)
	}
	tt.Key(0, ui.KeyUp)
	cur, _ = focusedAccessNode(tt)
	if cur.Name != copyNameLabel {
		t.Fatalf("expected KeyUp in context menu to return to %q, got %q", copyNameLabel, cur.Name)
	}

	// Tab must not escape the modal menu.
	tt.Key(0, ui.KeyTab)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Role != ui.RoleMenuItem {
		t.Fatalf("expected Tab to stay trapped inside modal context menu, got ok=%v node=%+v", ok, cur)
	}

	// Escape closes menu and restores focus to the triggering package card.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.menuPkg != nil {
		t.Fatalf("expected Escape to close context menu")
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != pkg.Pname {
		t.Fatalf("expected Escape from context menu to restore focus to %q, got ok=%v name=%q", pkg.Pname, ok, cur.Name)
	}

	// Open again via KeyContextMenu and activate Copy Name with Enter.
	tt.Key(0, ui.KeyContextMenu)
	if app.menuPkg == nil || app.menuPkg.Pname != pkg.Pname {
		t.Fatalf("expected KeyContextMenu on focused card %q to open context menu", pkg.Pname)
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != copyNameLabel {
		t.Fatalf("expected KeyContextMenu focus on %q, got ok=%v name=%q", copyNameLabel, ok, cur.Name)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.menuPkg != nil {
		t.Fatalf("expected Enter on menu item to close context menu")
	}
	if got := tt.Clipboard(); got != pkg.Pname {
		t.Fatalf("expected clipboard %q after activating Copy Name, got %q", pkg.Pname, got)
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != pkg.Pname {
		t.Fatalf("expected focus restored to %q after menu action, got ok=%v name=%q", pkg.Pname, ok, cur.Name)
	}
}

func TestDetailSheetFocusEntryTrapAndRestoration(t *testing.T) {
	app := mustTestApp(t)
	tt := newReducedMotionTester(app, 1280, 900)

	pkg := app.snap.Sections[0].Items[0]
	tabUntilFocused(t, tt, pkg.Pname, 30)

	// Open detail sheet with Enter.
	tt.Key(0, ui.KeyEnter)
	if app.selectedPkg == nil || app.selectedPkg.Pname != pkg.Pname {
		t.Fatalf("expected Enter on package card %q to open detail sheet", pkg.Pname)
	}

	wantFirst := app.t("detail.copyName", nil)
	if _, _, _, hasSource := app.packageSourceTarget(pkg); hasSource {
		wantFirst = app.t("detail.openSource", nil)
	}
	if isSafeHomepageURL(strVal(pkg.Homepage)) {
		wantFirst = app.t("detail.openHomepage", nil)
	}
	if isSafeDesktopID(strVal(pkg.DesktopID)) {
		wantFirst = app.t("detail.openApp", nil)
	}
	cur, ok := focusedAccessNode(tt)
	if !ok || cur.Name != wantFirst {
		t.Fatalf("expected detail sheet AutoFocus on %q, got ok=%v name=%q", wantFirst, ok, cur.Name)
	}

	// Tab cycles only inside the dialog actions.
	closeLabel := app.t("detail.close", nil)
	copyLabel := app.t("detail.copyName", nil)
	allowed := map[string]bool{
		wantFirst:                             true,
		copyLabel:                             true,
		closeLabel:                            true,
		app.t("detail.openApp", nil):          true,
		app.t("detail.openHomepage", nil):     true,
		app.t("detail.openSource", nil):       true,
		app.t("detail.copyVersion", nil):      true,
		app.t("detail.filterSection", nil):    true,
		app.t("detail.viewInSettings", nil):   true,
		app.t("detail.copyNixShell", nil):     true,
		app.t("detail.copyNixAttr", nil):      true,
		app.t("detail.copyModulePath", nil):   true,
		app.t("detail.showLessPrograms", nil): true,
	}
	if mod := strVal(pkg.Module); mod != "" {
		allowed[mod] = true
	}
	progs, _ := orderedPackagePrograms(pkg)
	for _, p := range progs {
		allowed[p] = true
	}
	if len(progs) > 8 {
		allowed[app.t("detail.showMorePrograms", map[string]any{"count": len(progs) - 8})] = true
	}
	if srcDisplay, _, _, hasSource := app.packageSourceTarget(pkg); hasSource && srcDisplay != "" {
		allowed[srcDisplay] = true
	}
	for i := 0; i < 12; i++ {
		tt.Key(0, ui.KeyTab)
		cur, ok = focusedAccessNode(tt)
		if !ok || !allowed[cur.Name] {
			t.Fatalf("Tab %d escaped detail sheet modal trap: ok=%v name=%q", i+1, ok, cur.Name)
		}
	}

	// Escape closes detail sheet and restores focus to triggering card.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.selectedPkg != nil {
		t.Fatalf("expected Escape to close detail sheet")
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != pkg.Pname {
		t.Fatalf("expected Escape from detail sheet to restore focus to %q, got ok=%v name=%q", pkg.Pname, ok, cur.Name)
	}

	// Reopen with Space, Tab to Close button, activate with Enter, verify restoration.
	tt.Key(0, ui.KeySpace)
	if app.selectedPkg == nil {
		t.Fatalf("expected Space on package card to open detail sheet")
	}
	tabUntilFocused(t, tt, closeLabel, 12)
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	if app.selectedPkg != nil {
		t.Fatalf("expected activating Close button to close detail sheet")
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != pkg.Pname {
		t.Fatalf("expected Close button to restore focus to %q, got ok=%v name=%q", pkg.Pname, ok, cur.Name)
	}
}

func TestCaramelIslandKeyboardExpandAndRestore(t *testing.T) {
	app := mustTestApp(t)
	// Narrow query to 1 package so Tab reaches Caramel Island quickly.
	app.query = app.snap.Sections[0].Items[0].Pname
	tt := newReducedMotionTester(app, 1280, 900)

	islandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
	tabUntilFocused(t, tt, islandLabel, 30)

	// Expand with Enter: focus moves to Refresh Now.
	tt.Key(0, ui.KeyEnter)
	if !app.island.expanded {
		t.Fatalf("expected Enter on Caramel Island to expand it")
	}
	refreshLabel := app.t("island.refreshNow", nil)
	closeLabel := app.t("island.close", nil)
	keepLabel := app.t("island.keepNoticesOpen", nil)
	shortcutsLabel := app.t("island.disableSingleKeyShortcuts", nil)
	cur, ok := focusedAccessNode(tt)
	if !ok || cur.Name != refreshLabel {
		t.Fatalf("expected expanded island focus on %q, got ok=%v name=%q", refreshLabel, ok, cur.Name)
	}

	// Tab moves to Close, then Keep notices open, then Disable single-key shortcuts, then wraps back to Refresh Now.
	tt.Key(0, ui.KeyTab)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != closeLabel {
		t.Fatalf("expected Tab in expanded island to focus %q, got ok=%v name=%q", closeLabel, ok, cur.Name)
	}
	tt.Key(0, ui.KeyTab)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != keepLabel {
		t.Fatalf("expected Tab in expanded island to focus %q, got ok=%v name=%q", keepLabel, ok, cur.Name)
	}
	tt.Key(0, ui.KeyTab)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != shortcutsLabel {
		t.Fatalf("expected Tab in expanded island to focus %q, got ok=%v name=%q", shortcutsLabel, ok, cur.Name)
	}
	tt.Key(0, ui.KeyTab)
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != refreshLabel {
		t.Fatalf("expected Tab in expanded island to wrap to %q, got ok=%v name=%q", refreshLabel, ok, cur.Name)
	}

	// Escape collapses island and restores focus to collapsed trigger.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if app.island.expanded {
		t.Fatalf("expected Escape to collapse Caramel Island")
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != islandLabel {
		t.Fatalf("expected collapse via Escape to restore focus to %q, got ok=%v name=%q", islandLabel, ok, cur.Name)
	}

	// Expand with Space, Tab to Close, activate with Space, verify restoration.
	tt.Key(0, ui.KeySpace)
	if !app.island.expanded {
		t.Fatalf("expected Space on Caramel Island to expand it")
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if app.island.expanded {
		t.Fatalf("expected Space on island Close button to collapse Caramel Island")
	}
	cur, ok = focusedAccessNode(tt)
	if !ok || cur.Name != islandLabel {
		t.Fatalf("expected island Close button to restore focus to %q, got ok=%v name=%q", islandLabel, ok, cur.Name)
	}

	// Expand again and verify clicking outside the modal island still collapses it.
	tt.Key(0, ui.KeySpace)
	if !app.island.expanded {
		t.Fatalf("expected Space on Caramel Island to re-expand it")
	}
	tt.ClickAt(20, 400)
	if app.island.expanded {
		t.Fatalf("expected clicking outside expanded modal Caramel Island to collapse it")
	}
}

func TestSettingsKeyboardActivation(t *testing.T) {
	app := mustTestApp(t)
	app.viewMode = viewSettings
	app.query = "fish"
	tt := newReducedMotionTester(app, 1280, 900)

	// Fish toggle activates with Space and Enter.
	_, lineCount := dedentCode(app.snap.Programs.Fish.InteractiveShellInit)
	if lineCount == 0 {
		t.Fatalf("expected non-empty fish InteractiveShellInit in embedded snapshot")
	}
	toggleLabel := app.t("card.lines", map[string]any{"n": lineCount})
	tabUntilFocused(t, tt, toggleLabel, 40)
	tt.Key(0, ui.KeySpace)
	if !app.fishCodeOpen {
		t.Fatalf("expected Space on fish script toggle to open code block")
	}
	tt.Key(0, ui.KeyEnter)
	if app.fishCodeOpen {
		t.Fatalf("expected Enter on fish script toggle to close code block")
	}

	// Inline setting tag activates with Enter and copies its value.
	aliases := app.snap.Programs.Fish.Aliases
	if len(aliases) > 0 {
		keys := sortedMapKeys(aliases)
		firstPair := keys[0] + "=" + aliases[keys[0]]
		tabUntilFocused(t, tt, prettyPath(firstPair), 40)
		tt.Key(0, ui.KeyEnter)
		if got := tt.Clipboard(); got != firstPair {
			t.Fatalf("expected Enter on inline tag to copy %q, got %q", firstPair, got)
		}
	}

	// Clickable scalar setting value activates with Space and copies its value.
	app.query = "core"
	tt.Frame()
	tz := app.snap.Core.Timezone
	if tz != "" {
		tabUntilFocused(t, tt, prettyPath(tz), 40)
		tt.Key(0, ui.KeySpace)
		if got := tt.Clipboard(); got != tz {
			t.Fatalf("expected Space on clickable setting value to copy %q, got %q", tz, got)
		}
	}
}

func TestKeyboardSearchFocusAndResultNavigation(t *testing.T) {
	t.Run("slash-and-ctrl-k-focus-search-and-text-input-guard", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)
		searchLabel := app.t("search.placeholder", nil)

		// '/' focuses the search field when not typing.
		tt.Key(0, ui.KeySlash)
		cur, ok := focusedAccessNode(tt)
		if !ok || cur.Name != searchLabel {
			t.Fatalf("expected '/' to focus search %q, got ok=%v name=%q", searchLabel, ok, cur.Name)
		}

		// Typing '/', 'j', and 'k' inside focused SearchField inserts text normally instead of triggering shortcuts.
		tt.Type("a/jk")
		if app.query != "a/jk" {
			t.Fatalf("expected typing 'a/jk' in focused SearchField to update query, got %q", app.query)
		}
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != searchLabel {
			t.Fatalf("expected focus to remain in search field while typing, got ok=%v name=%q", ok, cur.Name)
		}

		// Clear query, move focus away, then Ctrl+K refocuses search.
		app.query = ""
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		cur, _ = focusedAccessNode(tt)
		if cur.Name == searchLabel {
			t.Fatalf("expected Tab to move focus away from search field")
		}
		tt.Key(ui.Ctrl, ui.KeyK)
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != searchLabel {
			t.Fatalf("expected Ctrl+K to focus search %q, got ok=%v name=%q", searchLabel, ok, cur.Name)
		}
	})

	t.Run("search-enter-jk-stepping-clamping-and-enter-detail", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		// Narrow to a small section so clamping at both ends is fast to verify.
		app.sectionID = app.snap.Sections[0].ID
		tt.Frame()
		secs, _ := app.filteredSections()
		pkgs := visiblePackages(secs)
		if len(pkgs) < 2 {
			t.Fatalf("expected at least 2 visible packages in first section, got %d", len(pkgs))
		}

		// Focus search, press Enter to jump focus to first visible package card.
		tt.Key(ui.Ctrl, ui.KeyK)
		tt.Key(0, ui.KeyEnter)
		cur, ok := focusedAccessNode(tt)
		if !ok || cur.Name != pkgs[0].Pname {
			t.Fatalf("expected Enter in SearchField to focus first package %q, got ok=%v name=%q", pkgs[0].Pname, ok, cur.Name)
		}

		// 'k' at index 0 clamps at index 0.
		tt.Key(0, ui.KeyK)
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != pkgs[0].Pname {
			t.Fatalf("expected 'k' at first package to clamp at %q, got ok=%v name=%q", pkgs[0].Pname, ok, cur.Name)
		}

		// 'j' steps to the second package, 'k' steps back to the first.
		tt.Key(0, ui.KeyJ)
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != pkgs[1].Pname {
			t.Fatalf("expected 'j' to move focus to %q, got ok=%v name=%q", pkgs[1].Pname, ok, cur.Name)
		}
		tt.Key(0, ui.KeyK)
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != pkgs[0].Pname {
			t.Fatalf("expected 'k' to move focus back to %q, got ok=%v name=%q", pkgs[0].Pname, ok, cur.Name)
		}

		// Step to the end and verify 'j' clamps at the last package.
		for i := 0; i < len(pkgs)+2; i++ {
			tt.Key(0, ui.KeyJ)
		}
		lastPkg := pkgs[len(pkgs)-1]
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != lastPkg.Pname {
			t.Fatalf("expected 'j' to clamp at last package %q, got ok=%v name=%q", lastPkg.Pname, ok, cur.Name)
		}

		// Pressing Enter on the focused package card opens its detail sheet.
		tt.Key(0, ui.KeyEnter)
		if app.selectedPkg == nil || app.selectedPkg.Pname != lastPkg.Pname {
			t.Fatalf("expected Enter on focused package %q to open detail sheet, got %+v", lastPkg.Pname, app.selectedPkg)
		}
	})

	t.Run("overlay-open-guards", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)
		searchLabel := app.t("search.placeholder", nil)

		pkg := app.snap.Sections[0].Items[0]
		app.openDetailSheet(nil, pkg, app.overlayFocus.packageHandle(pkg.Pname))
		app.sheetOpenAt = tt.Now()
		tt.Frame()

		before, ok := focusedAccessNode(tt)
		if !ok {
			t.Fatalf("expected focused control inside open detail sheet")
		}

		// '/', Ctrl+K, 'j', and 'k' must be ignored while an overlay is open.
		tt.Key(0, ui.KeySlash)
		tt.Key(ui.Ctrl, ui.KeyK)
		tt.Key(0, ui.KeyJ)
		tt.Key(0, ui.KeyK)

		after, ok := focusedAccessNode(tt)
		if !ok || after.Name != before.Name || after.Name == searchLabel {
			t.Fatalf("expected shortcuts to be ignored while detail sheet is open: before=%q after=%q", before.Name, after.Name)
		}
	})

	t.Run("zero-results-and-settings-view-guards", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)
		searchLabel := app.t("search.placeholder", nil)

		// Zero results: j, k, and search Enter must not panic or steal focus unexpectedly.
		app.query = "zzzz-no-package-match"
		tt.Frame()
		tt.Key(0, ui.KeyJ)
		tt.Key(0, ui.KeyK)
		tt.Key(ui.Ctrl, ui.KeyK)
		tt.Key(0, ui.KeyEnter)
		cur, ok := focusedAccessNode(tt)
		if !ok || cur.Name != searchLabel {
			t.Fatalf("expected search Enter with zero results to keep focus on search, got ok=%v name=%q", ok, cur.Name)
		}

		// Settings view: j, k, and search Enter must not focus package cards.
		app.query = ""
		app.viewMode = viewSettings
		tt.Frame()
		tt.Key(ui.Ctrl, ui.KeyK)
		tt.Key(0, ui.KeyEnter)
		cur, ok = focusedAccessNode(tt)
		if !ok || cur.Name != searchLabel {
			t.Fatalf("expected search Enter in Settings view to keep focus on search, got ok=%v name=%q", ok, cur.Name)
		}
		tt.Key(0, ui.KeyTab)
		before, _ := focusedAccessNode(tt)
		tt.Key(0, ui.KeyJ)
		tt.Key(0, ui.KeyK)
		after, _ := focusedAccessNode(tt)
		if after.Name != before.Name {
			t.Fatalf("expected j/k to be no-ops in Settings view: before=%q after=%q", before.Name, after.Name)
		}
	})
	t.Run("disable-single-key-shortcuts-blocks-bare-keys-keeps-modifiers", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)
		searchLabel := app.t("search.placeholder", nil)
		islandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
		shortcutsLabel := app.t("island.disableSingleKeyShortcuts", nil)

		// Open Caramel Island and enable Disable single-key shortcuts via keyboard/click.
		if err := tt.Click(islandLabel); err != nil {
			t.Fatalf("click island: %v", err)
		}
		if err := tt.Click(shortcutsLabel); err != nil {
			t.Fatalf("click disable-single-key-shortcuts toggle: %v", err)
		}
		if !app.disableSingleKeyShortcuts {
			t.Fatalf("expected disableSingleKeyShortcuts=true after toggling")
		}
		// Focus remains inside modal dialog until closed.
		if !app.island.expanded {
			t.Fatalf("expected island to remain open after toggling preference")
		}
		tt.Key(0, ui.KeyEscape)
		tt.Frame()
		if app.island.expanded {
			t.Fatalf("expected Escape to close island")
		}

		// Overview view: focus a non-text control (installed tab / island) and verify '/', 'j', 'k' are blocked.
		tt.Key(0, ui.KeyTab)
		before, ok := focusedAccessNode(tt)
		if !ok || before.Name == searchLabel {
			t.Fatalf("expected focus on non-text control, got ok=%v name=%q", ok, before.Name)
		}
		for _, k := range []ui.Key{ui.KeySlash, ui.KeyJ, ui.KeyK} {
			tt.Key(0, k)
			after, ok := focusedAccessNode(tt)
			if !ok || after.Name != before.Name {
				t.Fatalf("overview: expected bare key %v to be blocked, before=%q after=%q", k, before.Name, after.Name)
			}
		}

		// Modifier shortcuts (Ctrl+K, Cmd+K, Cmd+F) and Tab still work.
		for _, modKey := range []struct {
			name string
			mod  ui.Modifiers
			key  ui.Key
		}{
			{"Ctrl+K", ui.Ctrl, ui.KeyK},
			{"Cmd+K", ui.Cmd, ui.KeyK},
			{"Cmd+F", ui.Cmd, ui.KeyF},
		} {
			tt.Key(0, ui.KeyTab)
			tt.Key(modKey.mod, modKey.key)
			cur, ok := focusedAccessNode(tt)
			if !ok || cur.Name != searchLabel {
				t.Fatalf("expected %s to focus search %q even with single-key shortcuts disabled, got ok=%v name=%q",
					modKey.name, searchLabel, ok, cur.Name)
			}
		}

		// Settings view: bare '/', 'j', 'k' must also not steal focus from a non-text control.
		app.viewMode = viewSettings
		tt.Frame()
		tt.Key(0, ui.KeyTab)
		beforeSet, ok := focusedAccessNode(tt)
		if !ok || beforeSet.Name == searchLabel {
			tt.Key(0, ui.KeyTab)
			beforeSet, ok = focusedAccessNode(tt)
		}
		if !ok || beforeSet.Name == searchLabel {
			t.Fatalf("settings: expected focus on non-text control, got ok=%v name=%q", ok, beforeSet.Name)
		}
		for _, k := range []ui.Key{ui.KeySlash, ui.KeyJ, ui.KeyK} {
			tt.Key(0, k)
			after, ok := focusedAccessNode(tt)
			if !ok || after.Name != beforeSet.Name {
				t.Fatalf("settings: expected bare key %v to be blocked, before=%q after=%q", k, beforeSet.Name, after.Name)
			}
		}
	})

	t.Run("search-go-enter-focuses-exact-go-card", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		tt.Key(ui.Ctrl, ui.KeyK)
		tt.Type("go")
		tt.Key(0, ui.KeyEnter)

		cur, ok := focusedAccessNode(tt)
		if !ok || cur.Name != "go" {
			t.Fatalf("expected pressing Enter after typing 'go' to focus exact package 'go', got ok=%v name=%q", ok, cur.Name)
		}
	})
}

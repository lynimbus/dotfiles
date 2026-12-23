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

func TestEvalCaramelFlow(t *testing.T) {
	t.Run("dist-lt-1-returns-target", func(t *testing.T) {
		a := caramelBlob{cx: 50, cy: 20, w: 80, h: 32, r: 16}
		b := caramelBlob{cx: 50.4, cy: 20.2, w: 80, h: 32, r: 16}
		outA, outB, outC, smoothK := evalCaramelFlow(a, b, 0.5, false)
		if outA.valid() || outC.valid() || outB != b || smoothK != 0 {
			t.Fatalf("expected early return of target blob, got A=%+v B=%+v C=%+v k=%.3f", outA, outB, outC, smoothK)
		}
	})

	t.Run("adjacent-horizontal", func(t *testing.T) {
		a := caramelBlob{cx: 40, cy: 16, w: 80, h: 32, r: 16}
		b := caramelBlob{cx: 130, cy: 16, w: 80, h: 32, r: 16}

		// Early pull: A stretches horizontally toward B, no bridge droplet yet.
		outA, outB, outC, smoothK := evalCaramelFlow(a, b, 0.10, false)
		if outA.w <= a.w || outA.cx <= a.cx {
			t.Fatalf("t=0.10 expected A to stretch right, got %+v", outA)
		}
		if outC.valid() {
			t.Fatalf("t=0.10 expected no bridge droplet before t=0.14, got %+v", outC)
		}
		if smoothK <= 0 || !outB.valid() {
			t.Fatalf("t=0.10 expected budding B and positive adhesion, got B=%+v k=%.3f", outB, smoothK)
		}

		// Mid transition: liquid bridge droplet is active and wider than tall horizontally.
		_, _, midC, midK := evalCaramelFlow(a, b, 0.35, false)
		if !midC.valid() || midC.w <= midC.h || midC.cx <= a.cx || midC.cx >= b.cx {
			t.Fatalf("t=0.35 expected horizontal bridge droplet between A and B, got %+v", midC)
		}
		if midK <= 0 {
			t.Fatalf("t=0.35 expected positive adhesion, got %.3f", midK)
		}

		// Overshoot keyframe at t=0.68: B overshoots wider (103.5%) and flatter (95.5%).
		_, overB, _, _ := evalCaramelFlow(a, b, 0.68, false)
		if overB.w <= b.w || overB.h >= b.h {
			t.Fatalf("t=0.68 expected horizontal overshoot (w>%.1f, h<%.1f), got %+v", b.w, b.h, overB)
		}

		// End of transition: settles to B with zero adhesion and no leftover blobs.
		endA, endB, endC, endK := evalCaramelFlow(a, b, 1.0, false)
		if endA.valid() || endC.valid() || math.Abs(float64(endK)) > 1e-4 {
			t.Fatalf("t=1.0 expected settled state, got A=%+v C=%+v k=%.4f", endA, endC, endK)
		}
		if math.Abs(float64(endB.cx-b.cx)) > 1e-3 || math.Abs(float64(endB.w-b.w)) > 1e-3 || math.Abs(float64(endB.h-b.h)) > 1e-3 {
			t.Fatalf("t=1.0 expected B=%+v, got %+v", b, endB)
		}
	})

	t.Run("distant-horizontal", func(t *testing.T) {
		a := caramelBlob{cx: 40, cy: 16, w: 80, h: 32, r: 16}
		b := caramelBlob{cx: 320, cy: 16, w: 80, h: 32, r: 16}

		// Early streak: A shrinking, droplet streaking horizontally, B has not bloomed yet.
		outA, outB, outC, smoothK := evalCaramelFlow(a, b, 0.25, true)
		if !outA.valid() || outA.w >= a.w {
			t.Fatalf("t=0.25 expected shrinking A, got %+v", outA)
		}
		if outB.valid() {
			t.Fatalf("t=0.25 expected no target bloom before t=0.44, got %+v", outB)
		}
		if !outC.valid() || outC.w <= outC.h || outC.cx <= a.cx || outC.cx >= b.cx {
			t.Fatalf("t=0.25 expected horizontal streaking droplet, got %+v", outC)
		}
		if smoothK <= 0 {
			t.Fatalf("t=0.25 expected positive adhesion, got %.3f", smoothK)
		}

		// Bloom phase after droplet arrival.
		midA, midB, midC, _ := evalCaramelFlow(a, b, 0.55, true)
		if midA.valid() {
			t.Fatalf("t=0.55 expected A gone after t=0.38, got %+v", midA)
		}
		if !midB.valid() || !midC.valid() {
			t.Fatalf("t=0.55 expected blooming B and landing droplet C, got B=%+v C=%+v", midB, midC)
		}

		// End of transition: settles to B.
		endA, endB, endC, endK := evalCaramelFlow(a, b, 1.0, true)
		if endA.valid() || endC.valid() || math.Abs(float64(endK)) > 1e-4 {
			t.Fatalf("t=1.0 expected settled distant state, got A=%+v C=%+v k=%.4f", endA, endC, endK)
		}
		if math.Abs(float64(endB.cx-b.cx)) > 1e-3 || math.Abs(float64(endB.w-b.w)) > 1e-3 || math.Abs(float64(endB.h-b.h)) > 1e-3 {
			t.Fatalf("t=1.0 expected B=%+v, got %+v", b, endB)
		}
	})

	t.Run("vertical-adjacent-and-distant", func(t *testing.T) {
		a := caramelBlob{cx: 40, cy: 20, w: 80, h: 32, r: 16}
		b := caramelBlob{cx: 40, cy: 120, w: 80, h: 32, r: 16}

		// Adjacent vertical: bridge droplet and overshoot orient along Y.
		_, _, adjC, _ := evalCaramelFlow(a, b, 0.35, false)
		if !adjC.valid() || adjC.h <= adjC.w || adjC.cy <= a.cy || adjC.cy >= b.cy {
			t.Fatalf("adjacent vertical t=0.35 expected vertical bridge droplet (h>w), got %+v", adjC)
		}
		_, adjOverB, _, _ := evalCaramelFlow(a, b, 0.68, false)
		if adjOverB.h <= b.h || adjOverB.w >= b.w {
			t.Fatalf("adjacent vertical t=0.68 expected vertical overshoot (h>%.1f, w<%.1f), got %+v", b.h, b.w, adjOverB)
		}

		// Distant vertical: streaking droplet stretches along Y (h > w).
		_, _, distC, _ := evalCaramelFlow(a, b, 0.35, true)
		if !distC.valid() || distC.h <= distC.w || distC.cy <= a.cy || distC.cy >= b.cy {
			t.Fatalf("distant vertical t=0.35 expected vertical streaking droplet (h>w), got %+v", distC)
		}
	})
}

func TestCaramelIslandShrinkToPopSettling(t *testing.T) {
	now := time.Unix(1000, 0)
	isl := newCaramelIsland()

	// Start from an expanded island (immediately snapped for deterministic setup).
	expanded := islandShape{W: 360, H: 168, R: 32}
	isl.To(expanded, true, true, now)

	// Collapse to a wider notice pill so the pop phase has horizontal travel too.
	finalPill := islandShape{W: 260, H: 34, R: 17}
	isl.To(finalPill, false, false, now)

	if isl.phase != islandShrink {
		t.Fatalf("expected islandShrink on collapse from expanded, got %v", isl.phase)
	}
	if isl.target != isl.bean {
		t.Fatalf("expected shrink stage to target bean %+v, got %+v", isl.bean, isl.target)
	}

	const dt = 1.0 / 60.0
	// Advance 11 frames (~0.1833s < 0.19s): must remain in islandShrink with alpha 0.
	for i := 0; i < 11; i++ {
		isl.advance(dt)
	}
	if isl.phase != islandShrink {
		t.Fatalf("expected islandShrink before 0.19s (age=%.4f), got %v", isl.age, isl.phase)
	}
	if isl.ContentAlpha() != 0 {
		t.Fatalf("expected ContentAlpha=0 during shrink, got %.3f", isl.ContentAlpha())
	}

	// Next frame crosses 0.19s (~0.20s): snaps H and R to bean, zeroes their velocity,
	// and hands off to islandPop targeting finalPill.
	isl.advance(dt)
	if isl.phase != islandPop {
		t.Fatalf("expected handoff to islandPop at >=0.19s, got %v", isl.phase)
	}
	if isl.cur.H != isl.bean.H || isl.cur.R != isl.bean.R {
		t.Fatalf("expected H/R snapped to bean (%.1f, %.1f), got (%.2f, %.2f)",
			isl.bean.H, isl.bean.R, isl.cur.H, isl.cur.R)
	}
	if isl.vel.H != 0 || isl.vel.R != 0 {
		t.Fatalf("expected H/R velocities zeroed at handoff, got (%.3f, %.3f)", isl.vel.H, isl.vel.R)
	}
	if isl.target != finalPill {
		t.Fatalf("expected islandPop target %+v, got %+v", finalPill, isl.target)
	}

	// Continue advancing until settled to islandStill.
	for i := 0; i < 120 && isl.phase != islandStill; i++ {
		isl.advance(dt)
	}
	if isl.phase != islandStill {
		t.Fatalf("expected islandPop to settle to islandStill, phase=%v age=%.3f cur=%+v vel=%+v",
			isl.phase, isl.age, isl.cur, isl.vel)
	}
	if isl.Width() != float32(finalPill.W) || isl.Height() != float32(finalPill.H) || isl.Radius() != float32(finalPill.R) {
		t.Fatalf("expected settled shape %+v, got w=%.2f h=%.2f r=%.2f",
			finalPill, isl.Width(), isl.Height(), isl.Radius())
	}
	if isl.ContentAlpha() != 1 {
		t.Fatalf("expected settled ContentAlpha=1, got %.3f", isl.ContentAlpha())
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

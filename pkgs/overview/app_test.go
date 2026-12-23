package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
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
	app := newOverviewApp(snap, tr, "", time.Time{}, false, false)
	t.Cleanup(app.icons.Close)
	return app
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
	var existing []struct {
		pname string
		path  string
	}
	var paths []string
	for _, sec := range app.snap.Sections {
		for _, pkg := range sec.Items {
			p := strVal(pkg.Icon)
			if p == "" {
				continue
			}
			if _, err := os.Stat(p); err != nil {
				continue // store path may not exist in an isolated sandbox
			}
			existing = append(existing, struct {
				pname string
				path  string
			}{pkg.Pname, p})
			paths = append(paths, p)
		}
	}
	app.icons.Prewarm(paths)
	app.icons.Wait()
	for _, item := range existing {
		if img := app.icons.Get(item.path); img == nil {
			t.Errorf("icon for %q failed to decode: %s", item.pname, item.path)
		}
	}
	t.Logf("decoded %d existing Nix store icons cleanly", len(existing))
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

	tr, err := loadI18n()
	if err != nil {
		t.Fatalf("loadI18n: %v", err)
	}
	snap, modTime, live, err := loadInitialSnapshot(snapshotPath)
	if err != nil {
		t.Fatalf("loadInitialSnapshot: %v", err)
	}
	app := newOverviewApp(snap, tr, "", modTime, live, false)
	tt := ui.NewTesterWith(app.view, 1280, 900, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})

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
	if !slices.Contains(opened, "https://example.com") {
		t.Fatalf("expected https://example.com in OpenedURLs, got %v", opened)
	}
	if !slices.Contains(opened, "http://example.org") {
		t.Fatalf("expected http://example.org in OpenedURLs, got %v", opened)
	}
	for _, unsafe := range unsafePkgs {
		hp := strVal(unsafe.Homepage)
		if slices.Contains(opened, hp) {
			t.Fatalf("unsafe URL %q must never appear in OpenedURLs, got %v", hp, opened)
		}
	}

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
}

func makeSyntheticPackages(n int) []Package {
	pkgs := make([]Package, n)
	for i := range n {
		desc := fmt.Sprintf("Synthetic package %d description", i)
		pkgs[i] = Package{
			Pname:       fmt.Sprintf("synthetic-pkg-%d", i),
			Description: &desc,
			Section:     "shell",
		}
	}
	return pkgs
}

func TestIsTransportUnavailable(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "context deadline exceeded", err: context.DeadlineExceeded, want: false},
		{name: "context canceled", err: context.Canceled, want: false},
		{
			name: "wrapped url deadline exceeded",
			err:  &url.Error{Op: "Post", URL: defaultHyMTEndpoint, Err: context.DeadlineExceeded},
			want: false,
		},
		{
			name: "non-dial read timeout",
			err:  &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded},
			want: false,
		},
		{
			name: "dial connection refused",
			err:  &url.Error{Op: "Post", URL: defaultHyMTEndpoint, Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}},
			want: true,
		},
		{
			name: "dial timeout",
			err:  &net.OpError{Op: "dial", Net: "tcp", Err: os.ErrDeadlineExceeded},
			want: true,
		},
		{
			name: "non-dial connection reset",
			err:  &net.OpError{Op: "read", Net: "tcp", Err: syscall.ECONNRESET},
			want: true,
		},
		{name: "generic http error", err: errors.New("hy-mt2 HTTP 500"), want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isTransportUnavailable(tc.err); got != tc.want {
				t.Fatalf("isTransportUnavailable(%v) = %v, want %v", tc.err, got, tc.want)
			}
		})
	}
}

func TestAutoTranslateParallelConcurrencyAndSpeedup(t *testing.T) {
	app := mustTestApp(t)
	pkgs := makeSyntheticPackages(8)
	app.snap = &Snapshot{
		Meta:     app.snap.Meta,
		Sections: []Section{{ID: "shell", Label: "Shell & CLI", Items: pkgs}},
	}

	const perItemDelay = 50 * time.Millisecond
	var inFlight atomic.Int32
	var maxInFlight atomic.Int32
	done := make(chan struct{}, 1)

	app.translateFunc = func(ctx context.Context, text string) (string, error) {
		cur := inFlight.Add(1)
		for {
			prev := maxInFlight.Load()
			if cur <= prev || maxInFlight.CompareAndSwap(prev, cur) {
				break
			}
		}
		defer inFlight.Add(-1)

		select {
		case <-time.After(perItemDelay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
		return "中文:" + text, nil
	}
	app.onTranslateDone = func() {
		done <- struct{}{}
	}

	start := time.Now()
	app.triggerTranslateMissing()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatalf("parallel translation did not finish")
	}
	elapsed := time.Since(start)

	if got := maxInFlight.Load(); got != defaultHyMTConcurrency {
		t.Fatalf("expected peak concurrency %d, got %d", defaultHyMTConcurrency, got)
	}
	serialFloor := time.Duration(len(pkgs)) * perItemDelay
	if elapsed >= serialFloor-50*time.Millisecond {
		t.Fatalf("expected speedup over serial floor (%v), took %v", serialFloor, elapsed)
	}
	for _, pkg := range pkgs {
		want := "中文:" + *pkg.Description
		if got := app.describe(pkg); got != want {
			t.Fatalf("pkg %s: expected %q, got %q", pkg.Pname, want, got)
		}
	}
}

func TestAutoTranslateContinuesAfterPerItemTimeout(t *testing.T) {
	app := mustTestApp(t)
	pkgs := makeSyntheticPackages(5)
	app.snap = &Snapshot{
		Meta:     app.snap.Meta,
		Sections: []Section{{ID: "shell", Label: "Shell & CLI", Items: pkgs}},
	}

	done := make(chan struct{}, 1)
	app.translateFunc = func(ctx context.Context, text string) (string, error) {
		switch text {
		case *pkgs[1].Description:
			return "", &url.Error{Op: "Post", URL: defaultHyMTEndpoint, Err: context.DeadlineExceeded}
		case *pkgs[2].Description:
			return "", &net.OpError{Op: "read", Net: "tcp", Err: os.ErrDeadlineExceeded}
		default:
			return "已翻译:" + text, nil
		}
	}
	app.onTranslateDone = func() {
		done <- struct{}{}
	}

	app.triggerTranslateMissing()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("translation did not finish after per-item timeouts")
	}

	for i, pkg := range pkgs {
		got := app.describe(pkg)
		if i == 1 || i == 2 {
			if got != *pkg.Description {
				t.Fatalf("timed-out pkg %s: expected English fallback %q, got %q", pkg.Pname, *pkg.Description, got)
			}
		} else {
			want := "已翻译:" + *pkg.Description
			if got != want {
				t.Fatalf("pkg %s: expected %q, got %q", pkg.Pname, want, got)
			}
		}
	}
}

func TestAutoTranslateAbortsFastOnConnectionRefused(t *testing.T) {
	app := mustTestApp(t)
	pkgs := makeSyntheticPackages(12)
	app.snap = &Snapshot{
		Meta:     app.snap.Meta,
		Sections: []Section{{ID: "shell", Label: "Shell & CLI", Items: pkgs}},
	}

	var calls atomic.Int32
	done := make(chan struct{}, 1)
	app.translateFunc = func(ctx context.Context, text string) (string, error) {
		calls.Add(1)
		return "", &url.Error{
			Op:  "Post",
			URL: defaultHyMTEndpoint,
			Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
		}
	}
	app.onTranslateDone = func() {
		done <- struct{}{}
	}

	app.triggerTranslateMissing()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatalf("translation did not abort promptly on connection refused")
	}

	if got := calls.Load(); got == 0 || got > defaultHyMTConcurrency+1 {
		t.Fatalf("expected fast abort after at most %d calls, got %d", defaultHyMTConcurrency+1, got)
	}
}

func writeTestPNG(t testing.TB, path string, size int) {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.SetNRGBA(x, y, color.NRGBA{
				R: uint8((x * 255) / max(size-1, 1)),
				G: uint8((y * 255) / max(size-1, 1)),
				B: 160,
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png.Encode: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func writeTestSVG(t testing.TB, path string) {
	t.Helper()
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 32 32"><rect width="32" height="32" rx="6" fill="#d97706"/></svg>`
	if err := os.WriteFile(path, []byte(svg), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func TestIconCacheAsyncGetAndOnReady(t *testing.T) {
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "app.png")
	writeTestPNG(t, pngPath, 32)

	release := make(chan struct{})
	var readyCount atomic.Int32
	ic := newIconCache(func() {
		readyCount.Add(1)
	})
	defer ic.Close()
	ic.decodeFunc = func(p string) ui.ImageSource {
		<-release
		return decodeIconFile(p)
	}

	start := time.Now()
	if got := ic.Get(pngPath); got != nil {
		t.Fatalf("expected cold Get to return nil, got %v", got)
	}
	if elapsed := time.Since(start); elapsed > 50*time.Millisecond {
		t.Fatalf("cold Get blocked for %v", elapsed)
	}

	// Second Get while pending must also return nil immediately without re-queuing.
	if got := ic.Get(pngPath); got != nil {
		t.Fatalf("expected pending Get to return nil, got %v", got)
	}

	close(release)
	ic.Wait()

	if got := ic.Get(pngPath); got == nil {
		t.Fatalf("expected decoded icon after background worker finished")
	}
	if got := readyCount.Load(); got != 1 {
		t.Fatalf("expected onReady to fire once, got %d", got)
	}
}

func TestIconCacheDeduplicatesAndCachesFailures(t *testing.T) {
	dir := t.TempDir()
	svgPath := filepath.Join(dir, "icon.svg")
	writeTestSVG(t, svgPath)
	missingPath := filepath.Join(dir, "does-not-exist.png")

	var mu sync.Mutex
	calls := make(map[string]int)
	var readyCount atomic.Int32
	ic := newIconCache(func() {
		readyCount.Add(1)
	})
	defer ic.Close()
	ic.decodeFunc = func(p string) ui.ImageSource {
		mu.Lock()
		calls[p]++
		mu.Unlock()
		return decodeIconFile(p)
	}

	// Failed path should decode once, cache nil, and never trigger onReady.
	ic.Prewarm([]string{missingPath, missingPath, ""})
	ic.Wait()
	if got := ic.Get(missingPath); got != nil {
		t.Fatalf("expected nil for missing icon, got %v", got)
	}
	ic.Prewarm([]string{missingPath})
	ic.Wait()
	if got := readyCount.Load(); got != 0 {
		t.Fatalf("expected 0 onReady callbacks for failed icon, got %d", got)
	}

	// Concurrent Get and Prewarm for the same valid path must decode exactly once.
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = ic.Get(svgPath)
			ic.Prewarm([]string{svgPath, svgPath})
		}()
	}
	wg.Wait()
	ic.Wait()

	if got := ic.Get(svgPath); got == nil {
		t.Fatalf("expected decoded SVG icon")
	}
	mu.Lock()
	defer mu.Unlock()
	if calls[missingPath] != 1 {
		t.Fatalf("expected missing path to decode once, got %d", calls[missingPath])
	}
	if calls[svgPath] != 1 {
		t.Fatalf("expected svg path to decode once under concurrency, got %d", calls[svgPath])
	}
}

func TestIconCacheBatchesOnReadyAndClosesCleanly(t *testing.T) {
	dir := t.TempDir()
	const count = 10
	paths := make([]string, count)
	for i := range count {
		p := filepath.Join(dir, fmt.Sprintf("icon-%d.svg", i))
		writeTestSVG(t, p)
		paths[i] = p
	}

	var readyCount atomic.Int32
	ic := newIconCache(func() {
		readyCount.Add(1)
	})
	ic.Prewarm(paths)
	ic.Wait()

	for _, p := range paths {
		if ic.Get(p) == nil {
			t.Fatalf("expected cached icon for %s", p)
		}
	}
	gotCallbacks := readyCount.Load()
	if gotCallbacks == 0 || gotCallbacks >= count {
		t.Fatalf("expected batched onReady count in (0, %d), got %d", count, gotCallbacks)
	}

	// Close must be idempotent and safe to call multiple times.
	ic.Close()
	ic.Close()
	if got := ic.Get(filepath.Join(dir, "after-close.svg")); got != nil {
		t.Fatalf("expected nil for uncached path after Close, got %v", got)
	}
}

func TestRefreshPrewarmsUpdatedSnapshotIcons(t *testing.T) {
	app := mustTestApp(t)
	dir := t.TempDir()
	pngPath := filepath.Join(dir, "refreshed.png")
	svgPath := filepath.Join(dir, "refreshed.svg")
	writeTestPNG(t, pngPath, 32)
	writeTestSVG(t, svgPath)

	updated := *app.snap
	updated.Sections = []Section{
		{
			ID:    "desktop",
			Label: "Desktop",
			Items: []Package{
				{Pname: "png-app", Section: "desktop", Icon: &pngPath},
				{Pname: "svg-app", Section: "desktop", Icon: &svgPath},
			},
		},
	}

	done := make(chan struct{}, 1)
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

	app.icons.Wait()
	if app.icons.Get(pngPath) == nil {
		t.Fatalf("expected refreshed PNG icon to be prewarmed")
	}
	if app.icons.Get(svgPath) == nil {
		t.Fatalf("expected refreshed SVG icon to be prewarmed")
	}
}

func BenchmarkIconCacheGetCold(b *testing.B) {
	dir := b.TempDir()
	paths := make([]string, 28)
	for i := range paths {
		if i < 16 {
			p := filepath.Join(dir, fmt.Sprintf("icon-%02d.png", i))
			writeTestPNG(b, p, 256)
			paths[i] = p
		} else {
			p := filepath.Join(dir, fmt.Sprintf("icon-%02d.svg", i))
			writeTestSVG(b, p)
			paths[i] = p
		}
	}

	b.Run("async-cold-get", func(b *testing.B) {
		for range b.N {
			ic := newIconCache(nil)
			for _, p := range paths {
				_ = ic.Get(p)
			}
			b.StopTimer()
			ic.Close()
			b.StartTimer()
		}
	})

	b.Run("sync-decode-file", func(b *testing.B) {
		for range b.N {
			for _, p := range paths {
				_ = decodeIconFile(p)
			}
		}
	})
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
	app := newOverviewApp(snap, tr, "", time.Time{}, false, false)
	b.Cleanup(app.icons.Close)
	return app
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

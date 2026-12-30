package main

import (
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestCaramelIslandPhysics(t *testing.T) {
	app := mustTestApp(t)
	tt := ui.NewTester(app.view, 1280, 900)

	// Expand Caramel Island and verify analytical 3-spring expansion settles cleanly.
	app.island = newCaramelIsland()
	tt.Frame()
	islandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
	if err := tt.Click(islandLabel); err != nil {
		t.Fatalf("click island (%q): %v", islandLabel, err)
	}
	if !app.island.expanded {
		t.Fatalf("expected island to be expanded")
	}
	tt.Advance(1200 * time.Millisecond)
	if app.island.phase != islandStill {
		t.Fatalf("expected island expand spring to settle, phase=%v", app.island.phase)
	}
	if math.Abs(float64(app.island.Height())-islandExpandedBaseHeight) > 1.5 {
		t.Fatalf("expected expanded island height ~%.0f, got %.2f", islandExpandedBaseHeight, app.island.Height())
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

func TestCaramelIslandCJKWidthAndLocalizedLabels(t *testing.T) {
	if got := displayWidth("abc123"); got != 6 {
		t.Fatalf("displayWidth(latin) = %d, want 6", got)
	}
	if got := displayWidth("个软件包"); got != 8 {
		t.Fatalf("displayWidth(cjk) = %d, want 8", got)
	}
	if got := displayWidth("nixos128 个软件"); got != 15 {
		t.Fatalf("displayWidth(mixed) = %d, want 15", got)
	}

	// Equal-rune Chinese strings must produce wider capsules than Latin strings.
	latinIdle := islandIdleWidth("nixos", "128 pkgs", 1, 1280) // 13 runes, 13 units
	zhIdle := islandIdleWidth("nixos", "128 个软件包", 1, 1280)    // 13 runes, 17 units
	if zhIdle <= latinIdle {
		t.Fatalf("expected Chinese idle pill wider than equal-rune Latin: zh=%.1f latin=%.1f", zhIdle, latinIdle)
	}

	latinFlash := islandNoticeWidth("Updated 128 pkgs", 1, 1280) // 16 runes, 16 units
	zhFlash := islandNoticeWidth("已更新 · 128 个软件包！", 1, 1280)     // 15 runes, 23 units
	if zhFlash <= latinFlash {
		t.Fatalf("expected Chinese flash pill wider than Latin: zh=%.1f latin=%.1f", zhFlash, latinFlash)
	}

	// Standard Chinese pill and flash strings must fit without clipping to the old 184px/340px ceilings.
	if got := islandIdleWidth("nixos", "128 个软件", 1, 1280); got <= 184 {
		t.Fatalf("expected zh idle pill > 184px to avoid CJK clipping, got %.1f", got)
	}
	if got := islandNoticeWidth("已复制 ungoogled-chromium-wayland", 1, 1280); got <= 340 {
		t.Fatalf("expected long zh flash pill > 340px, got %.1f", got)
	}

	// Narrow windows must clamp capsule width to <= winW - 32.
	for _, winW := range []float32{220, 260, 320} {
		if w := islandIdleWidth("nixos-long-hostname", "128 个软件包", 1, winW); w > float64(winW)-32 {
			t.Errorf("idle width %.1f exceeded winW-32 (%.1f) for winW=%.1f", w, float64(winW)-32, winW)
		}
		if w := islandNoticeWidth("已更新 · 128 个软件包 · 正在同步状态", 1, winW); w > float64(winW)-32 {
			t.Errorf("flash width %.1f exceeded winW-32 (%.1f) for winW=%.1f", w, float64(winW)-32, winW)
		}
	}

	// SyncScale must match Flash notice width for CJK text and narrow windows.
	for _, winW := range []int{1280, 260} {
		const notice = "已复制 ungoogled-chromium-wayland"
		var flashW, syncW float64

		// Measure width produced by Flash directly at TextScale=1.5.
		islFlash := newCaramelIsland()
		triggerFlash := false
		ttFlash := ui.NewTester(func(c *ui.Context) {
			if triggerFlash {
				islFlash.FlashPersistent(c, notice, true)
				triggerFlash = false
			}
			flashW = islFlash.final.W
		}, winW, 900)
		ttFlash.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.5})
		triggerFlash = true
		ttFlash.Frame()

		// Measure width produced by Flash at 1.0 followed by SyncScale to 1.5.
		islSync := newCaramelIsland()
		triggerSync := false
		ttSync := ui.NewTester(func(c *ui.Context) {
			if triggerSync {
				islSync.FlashPersistent(c, notice, true)
				triggerSync = false
			}
			w, h := c.Size()
			islSync.SyncScale(c, c.Preferences().TextScale, w, h, 0)
			syncW = islSync.final.W
		}, winW, 900)
		ttSync.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.0})
		triggerSync = true
		ttSync.Frame()
		ttSync.SetPreferences(ui.Preferences{ReduceMotion: true, TextScale: 1.5})
		ttSync.Frame()

		wantW := islandNoticeWidth(notice, 1.5, float32(winW))
		if math.Abs(flashW-wantW) > 1e-6 || math.Abs(syncW-flashW) > 1e-6 {
			t.Fatalf("winW=%d: SyncScale width %.2f != Flash width %.2f (want %.2f)", winW, syncW, flashW, wantW)
		}
		if winW == 260 && syncW > float64(winW)-32 {
			t.Fatalf("winW=%d: SyncScale notice width %.2f exceeded winW-32", winW, syncW)
		}
	}

	// Collapsed and expanded Caramel Island accessibility labels must localize in both zh and en.
	for _, code := range []string{"zh", "en"} {
		app := mustTestApp(t)
		app.setLocale(code)
		tt := newReducedMotionTester(app, 1280, 900)
		wantLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
		if err := tt.Click(wantLabel); err != nil {
			t.Fatalf("locale %s: click collapsed island %q: %v", code, wantLabel, err)
		}
		if !app.island.expanded {
			t.Fatalf("locale %s: expected island expanded after clicking %q", code, wantLabel)
		}
		// Verify expanded dialog accessibility node also carries localized label.
		foundDialog := false
		for _, node := range tt.AccessAll() {
			if node.Role == ui.RoleDialog && node.Name == wantLabel {
				foundDialog = true
				break
			}
		}
		if !foundDialog {
			t.Fatalf("locale %s: expected expanded island RoleDialog with label %q", code, wantLabel)
		}
	}
}

func TestCaramelIslandNoticeTimingPauseAndPersistence(t *testing.T) {
	t.Run("persistent-notice-survives-past-3s-and-dismisses", func(t *testing.T) {
		app := mustTestApp(t)
		tt := newReducedMotionTester(app, 1280, 900)

		app.island.QueueFlash("Refresh failed", 0, true)
		tt.Frame()
		if app.island.noticeText != "Refresh failed" || !app.island.noticePersistent {
			t.Fatalf("expected persistent notice queued and drained, got text=%q persistent=%v",
				app.island.noticeText, app.island.noticePersistent)
		}
		// Must stay open past 3s (and even 10s).
		tt.Advance(10 * time.Second)
		if app.island.noticeText != "Refresh failed" {
			t.Fatalf("expected persistent notice to remain visible after 10s, got %q", app.island.noticeText)
		}

		// Expand island and dismiss the notice manually.
		baseLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
		if err := tt.Click(baseLabel + " — Refresh failed"); err != nil {
			t.Fatalf("click island with persistent notice: %v", err)
		}
		if err := tt.Click(app.t("island.dismiss", nil)); err != nil {
			t.Fatalf("click dismiss notice: %v", err)
		}
		if app.island.noticeText != "" || app.island.noticePersistent {
			t.Fatalf("expected manual dismiss to clear notice, got text=%q persistent=%v",
				app.island.noticeText, app.island.noticePersistent)
		}
	})

	t.Run("focus-pauses-timed-notice-and-resumes-on-blur", func(t *testing.T) {
		app := mustTestApp(t)
		app.query = app.snap.Sections[0].Items[0].Pname
		tt := newReducedMotionTester(app, 1280, 900)

		app.island.QueueFlash("Copied ripgrep", 1800*time.Millisecond, false)
		tt.Frame()
		if app.island.noticeText != "Copied ripgrep" {
			t.Fatalf("expected timed notice active, got %q", app.island.noticeText)
		}

		// Focus the collapsed island pill via Tab so notice timer pauses.
		baseLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname})
		noticeLabel := baseLabel + " — Copied ripgrep"
		tabUntilFocused(t, tt, noticeLabel, 30)
		tt.Frame()
		if !app.island.noticePaused {
			t.Fatalf("expected focused island pill to pause notice timer")
		}

		// Advance well past 1.8s while focused: notice must remain open.
		tt.Advance(5 * time.Second)
		if app.island.noticeText != "Copied ripgrep" {
			t.Fatalf("expected paused notice to remain open while focused, got %q", app.island.noticeText)
		}

		// Move focus away from the island pill: timer resumes and expires.
		tt.Key(0, ui.KeyTab)
		tt.Frame()
		if app.island.noticePaused {
			t.Fatalf("expected blurred island pill to resume notice timer")
		}
		tt.Advance(2500 * time.Millisecond)
		if app.island.noticeText != "" {
			t.Fatalf("expected resumed notice to expire after remaining duration, got %q", app.island.noticeText)
		}
	})

	t.Run("keep-notices-open-preference", func(t *testing.T) {
		app := mustTestApp(t)
		app.keepNoticesOpen = true
		tt := newReducedMotionTester(app, 1280, 900)

		// Trigger a copy notice via detail sheet.
		pkg := app.snap.Sections[0].Items[0]
		app.selectedPkg = &pkg
		app.sheetOpenAt = tt.Now()
		tt.Frame()
		if err := tt.Click(app.t("detail.copyName", nil)); err != nil {
			t.Fatalf("click copy name: %v", err)
		}
		if app.island.noticeText == "" || !app.island.noticePersistent {
			t.Fatalf("expected KeepNoticesOpen to make copy notice persistent, got text=%q persistent=%v",
				app.island.noticeText, app.island.noticePersistent)
		}
		tt.Advance(6 * time.Second)
		if app.island.noticeText == "" {
			t.Fatalf("expected persistent notice under KeepNoticesOpen to survive 6s")
		}
	})
}

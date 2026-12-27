package main

import (
	"math"
	"sync"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
	"golang.org/x/text/width"
)

// islandShape describes real layout dimensions (never scale) for CaramelIsland.
type islandShape struct {
	W, H, R float64
}

type islandPhase int

const (
	islandStill islandPhase = iota
	islandExpand
	islandShrink
	islandPop
)

type springParams struct {
	K, Z float64
}

// Exact spring constants from wave2234/caramel-pudding/island.js.
var islandPhases = map[islandPhase]springParams{
	islandExpand: {K: 280, Z: 0.80}, // slight gentle overshoot on open
	islandShrink: {K: 1200, Z: 1.0}, // critically damped, crisp 190ms collapse
	islandPop:    {K: 200, Z: 0.65}, // light bounce when pill content changes
}

// Timing and settle constants for CaramelIsland phase transitions.
const (
	islandShrinkSnapSec        = 0.19
	islandExpandFadeDelay      = 0.075
	islandExpandFadeDuration   = 0.225
	islandExpandRevealProgress = 0.40
	islandPopRevealStart       = 0.20
	islandPopRevealSpan        = 0.60
	islandExpandMinSettleSec   = 0.55
	islandPopMinSettleSec      = 0.57
	islandSettleAgeEpsilon     = 0.0001
	islandSettleMinDivisor     = 30.0
	islandSettleRelTol         = 0.006
	islandSettleVelMult        = 8.0
)

// springStep advances a unit-mass damped harmonic oscillator analytically over
// dt seconds. Exact analytical stepping is unconditionally stable at any FPS.
func springStep(x, v, goal, k, z, dt float64) (float64, float64) {
	d := x - goal
	w := math.Sqrt(k)
	decay := math.Exp(-z * w * dt)
	if z >= 1.0 {
		b := v + w*d
		return goal + (d+b*dt)*decay, (v - w*b*dt) * decay
	}
	wd := w * math.Sqrt(1.0-z*z)
	b := (v + z*w*d) / wd
	c := math.Cos(wd * dt)
	s := math.Sin(wd * dt)
	off := d*c + b*s
	return goal + off*decay, ((-d*wd*s + b*wd*c) - z*w*off) * decay
}

func stepIslandShape(cur, vel, target islandShape, params springParams, dt float64) (islandShape, islandShape) {
	var nextCur, nextVel islandShape
	nextCur.W, nextVel.W = springStep(cur.W, vel.W, target.W, params.K, params.Z, dt)
	nextCur.H, nextVel.H = springStep(cur.H, vel.H, target.H, params.K, params.Z, dt)
	nextCur.R, nextVel.R = springStep(cur.R, vel.R, target.R, params.K, params.Z, dt)
	return nextCur, nextVel
}

func islandAxisSettled(cur, vel, start, target, minTol float64) bool {
	tol := math.Max(minTol, math.Abs(target-start)*islandSettleRelTol)
	return math.Abs(cur-target) <= tol && math.Abs(vel) <= tol*islandSettleVelMult
}

type islandNotice struct {
	text       string
	dur        time.Duration
	persistent bool
}

// CaramelIsland implements the floating top status capsule using three
// analytical damped springs (width, height, corner radius).
type CaramelIsland struct {
	bean      islandShape
	cur       islandShape
	vel       islandShape
	start     islandShape
	target    islandShape
	final     islandShape
	phase     islandPhase
	age       float64
	expanded  bool
	textScale float64

	inA      float64
	lastTick time.Time

	// Transient or persistent pill message (e.g., copy confirmation or refresh status).
	noticeText       string
	noticeUntil      time.Time
	noticePersistent bool
	noticePaused     bool
	noticeRemaining  time.Duration
	lastNotice       string

	// Thread-safe queue for async notices routed into the next Step(c) frame.
	noticeMu      sync.Mutex
	pendingNotice *islandNotice
}

func islandCompactHeight(scale float64) float64 {
	if scale <= 0 {
		scale = 1
	}
	return math.Round(34 * scale)
}

func islandCompactRadius(scale float64) float64 {
	return islandCompactHeight(scale) * 0.5
}

func islandClampWidth(w float64, winWidth float32, margin float64) float64 {
	if winWidth <= 0 {
		return w
	}
	maxW := math.Max(120, float64(winWidth)-margin)
	if w > maxW {
		return maxW
	}
	return w
}

func islandCompactWidth(text string, scale float64, winWidth float32) float64 {
	if scale <= 0 {
		scale = 1
	}
	w := float64(len([]rune(text))*8+78) * scale
	minW := 184 * scale
	maxW := 290 * scale
	if w < minW {
		w = minW
	}
	if w > maxW {
		w = maxW
	}
	return islandClampWidth(w, winWidth, 20)
}

func islandNoticeWidth(text string, scale float64, winWidth float32) float64 {
	if scale <= 0 {
		scale = 1
	}
	w := float64(len([]rune(text))*9+76) * scale
	minW := 190 * scale
	maxW := 340 * scale
	if w < minW {
		w = minW
	}
	if w > maxW {
		w = maxW
	}
	return islandClampWidth(w, winWidth, 20)
}

func islandExpandedShape(scale float64, winWidth, winHeight float32) islandShape {
	if scale <= 0 {
		scale = 1
	}
	maxW := math.Max(160, float64(winWidth)-32)
	if winWidth <= 0 {
		maxW = 396 * scale
	}
	w := math.Min(396*scale, maxW)
	minW := math.Min(280*scale, maxW)
	if w < minW {
		w = minW
	}
	h := math.Round(168 * scale)
	if winHeight > 0 {
		maxH := math.Max(120, float64(winHeight)-24)
		if h > maxH {
			h = maxH
		}
	}
	r := math.Min(32*scale, h*0.5)
	return islandShape{W: w, H: h, R: r}
}

func newCaramelIsland() *CaramelIsland {
	bean := islandShape{W: 184, H: islandCompactHeight(1), R: islandCompactRadius(1)}
	return &CaramelIsland{
		bean:      bean,
		cur:       bean,
		start:     bean,
		target:    bean,
		final:     bean,
		phase:     islandStill,
		textScale: 1,
		inA:       1,
	}
}

// SyncScale updates CaramelIsland's base capsule and active target geometry
// when desktop TextScale changes dynamically between frames.
func (is *CaramelIsland) SyncScale(c *ui.Context, scale float32, winW, winH float32) bool {
	s := float64(normalizeTextScale(scale))
	if math.Abs(is.textScale-s) <= 1e-4 {
		return false
	}
	oldScale := is.textScale
	if oldScale <= 0 {
		oldScale = 1
	}
	is.textScale = s
	is.bean.H = islandCompactHeight(s)
	is.bean.R = islandCompactRadius(s)
	is.bean.W = islandClampWidth(math.Max(184*s, is.bean.W*(s/oldScale)), winW, 20)

	now := c.Now()
	if is.expanded {
		is.To(islandExpandedShape(s, winW, winH), true, true, now)
	} else if is.noticeText != "" {
		w := islandNoticeWidth(is.noticeText, s, winW)
		is.To(islandShape{W: w, H: is.bean.H, R: is.bean.R}, false, true, now)
	} else {
		is.To(is.bean, false, true, now)
	}
	return true
}

func (is *CaramelIsland) To(goal islandShape, open, reduceMotion bool, now time.Time) {
	is.final = goal
	is.expanded = open
	if reduceMotion {
		is.cur = goal
		is.vel = islandShape{}
		is.phase = islandStill
		is.inA = 1
		is.lastTick = now
		return
	}
	is.inA = 0
	is.lastTick = now
	if !open && (is.cur.H > is.bean.H+0.5 || is.phase == islandExpand) {
		is.begin(islandShrink, is.bean)
	} else if open {
		is.begin(islandExpand, goal)
	} else {
		is.begin(islandPop, goal)
	}
}

func (is *CaramelIsland) begin(p islandPhase, goal islandShape) {
	is.phase = p
	is.age = 0
	is.start = is.cur
	is.target = goal
}

func (is *CaramelIsland) progress() float64 {
	d := is.target.W - is.start.W
	if math.Abs(d) < 0.5 {
		return math.Min(1, is.age/0.20)
	}
	p := (is.cur.W - is.start.W) / d
	if p < 0 {
		return 0
	}
	if p > 1.1 {
		return 1.1
	}
	return p
}

// Step advances the island springs up to now, requesting another frame only
// while the springs are in motion.
func (is *CaramelIsland) Step(c *ui.Context) {
	now := c.Now()
	rm := c.Preferences().ReduceMotion

	// Drain any async notice queued outside a frame context so pill width
	// recalculation (is.To) and wakeup timer (c.After) always execute.
	is.noticeMu.Lock()
	pending := is.pendingNotice
	is.pendingNotice = nil
	is.noticeMu.Unlock()
	if pending != nil {
		if pending.persistent {
			is.FlashPersistent(c, pending.text, rm)
		} else {
			is.Flash(c, pending.text, pending.dur, rm)
		}
	}

	if is.noticeText != "" && !is.noticePersistent && !is.noticePaused && !is.noticeUntil.IsZero() {
		if now.After(is.noticeUntil) {
			is.noticeText = ""
			is.noticeUntil = time.Time{}
			is.noticeRemaining = 0
			if !is.expanded {
				is.To(is.bean, false, rm, now)
			}
		} else {
			c.After(is.noticeUntil.Sub(now) + 40*time.Millisecond)
		}
	}
	if is.phase == islandStill {
		is.lastTick = now
		return
	}
	if rm {
		is.cur = is.final
		is.vel = islandShape{}
		is.inA = 1
		is.phase = islandStill
		is.lastTick = now
		return
	}
	dt := 1.0 / 60.0
	if !is.lastTick.IsZero() {
		raw := now.Sub(is.lastTick).Seconds()
		if raw > 0 {
			dt = math.Min(0.05, raw)
		}
	}
	is.lastTick = now
	is.advance(dt)
	if is.phase != islandStill {
		c.Invalidate()
	}
}

func (is *CaramelIsland) advance(dt float64) {
	if is.phase == islandStill {
		return
	}
	is.age += dt

	is.cur, is.vel = stepIslandShape(is.cur, is.vel, is.target, islandPhases[is.phase], dt)

	switch is.phase {
	case islandShrink:
		is.inA = 0
		// Two-stage collapse from island.js: after 190ms snap height/radius
		// back to capsule, then settle width horizontally with pop spring.
		if is.age >= islandShrinkSnapSec {
			is.cur.H = is.bean.H
			is.cur.R = is.bean.R
			is.vel.H, is.vel.R = 0, 0
			is.begin(islandPop, is.final)
		}
	case islandExpand:
		a := math.Max(0, math.Min(1, (is.age-islandExpandFadeDelay)/islandExpandFadeDuration))
		if is.progress() < islandExpandRevealProgress {
			is.inA = 0
		} else {
			is.inA = a
		}
	case islandPop:
		pr := is.progress()
		is.inA = math.Max(0, math.Min(1, (pr-islandPopRevealStart)/islandPopRevealSpan))
	}

	is.trySettle()
}

func (is *CaramelIsland) isSettled() bool {
	minTol := is.bean.H / islandSettleMinDivisor
	return islandAxisSettled(is.cur.W, is.vel.W, is.start.W, is.target.W, minTol) &&
		islandAxisSettled(is.cur.H, is.vel.H, is.start.H, is.target.H, minTol) &&
		islandAxisSettled(is.cur.R, is.vel.R, is.start.R, is.target.R, minTol)
}

func (is *CaramelIsland) trySettle() {
	if is.phase != islandExpand && is.phase != islandPop {
		return
	}
	minSettle := islandExpandMinSettleSec
	if is.phase == islandPop {
		minSettle = islandPopMinSettleSec
	}
	if is.age+islandSettleAgeEpsilon < minSettle || !is.isSettled() {
		return
	}
	is.cur = is.target
	is.vel = islandShape{}
	is.inA = 1
	is.phase = islandStill
}

func (is *CaramelIsland) Width() float32  { return float32(math.Max(60, is.cur.W)) }
func (is *CaramelIsland) Height() float32 { return float32(math.Max(28, is.cur.H)) }
func (is *CaramelIsland) Radius() float32 { return float32(math.Max(8, is.cur.R)) }
func (is *CaramelIsland) ContentAlpha() float32 {
	if is.phase == islandStill {
		return 1
	}
	return float32(is.inA)
}

// displayWidth returns the East Asian display width of s in narrow glyph
// units, counting wide/fullwidth runes (such as CJK ideographs) as 2,
// non-spacing combining marks as 0, and other runes as 1.
func displayWidth(s string) int {
	w := 0
	for _, r := range s {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		switch width.LookupRune(r).Kind() {
		case width.EastAsianWide, width.EastAsianFullwidth:
			w += 2
		default:
			w++
		}
	}
	return w
}

func clampIslandWidth(w, minW, maxW, winW float64) float64 {
	if winW > 0 {
		avail := winW - 32
		if avail < maxW {
			maxW = avail
		}
		if maxW < minW {
			minW = maxW
		}
	}
	if maxW < 60 {
		maxW = 60
	}
	if minW < 60 {
		minW = 60
	}
	return math.Max(minW, math.Min(maxW, w))
}

func islandIdleWidth(pillText, pillRight string, winW float64) float64 {
	units := displayWidth(pillText) + displayWidth(pillRight)
	return clampIslandWidth(float64(units)*8+78, 184, 340, winW)
}

func islandFlashWidth(text string, winW float64) float64 {
	units := displayWidth(text)
	return clampIslandWidth(float64(units)*9+76, 190, 420, winW)
}

func (is *CaramelIsland) pillWidthForText(c *ui.Context, text string) float64 {
	scale := float64(normalizeTextScale(c.Preferences().TextScale))
	winW, _ := c.Size()
	w := math.Max(islandNoticeWidth(text, scale, winW), islandFlashWidth(text, float64(winW)))
	if maxW := float64(winW) - 32; maxW > 0 && w > maxW {
		w = maxW
	}
	return w
}

func (is *CaramelIsland) Flash(c *ui.Context, text string, dur time.Duration, reduceMotion bool) {
	now := c.Now()
	is.noticeText = text
	is.lastNotice = text
	is.noticePersistent = false
	is.noticePaused = false
	is.noticeRemaining = dur
	is.noticeUntil = now.Add(dur)
	if !is.expanded {
		scale := float64(normalizeTextScale(c.Preferences().TextScale))
		is.To(islandShape{W: is.pillWidthForText(c, text), H: islandCompactHeight(scale), R: islandCompactRadius(scale)}, false, reduceMotion, now)
	}
	c.After(dur + 40*time.Millisecond)
}

func (is *CaramelIsland) FlashPersistent(c *ui.Context, text string, reduceMotion bool) {
	now := c.Now()
	is.noticeText = text
	is.lastNotice = text
	is.noticePersistent = true
	is.noticePaused = false
	is.noticeRemaining = 0
	is.noticeUntil = time.Time{}
	if !is.expanded {
		scale := float64(normalizeTextScale(c.Preferences().TextScale))
		is.To(islandShape{W: is.pillWidthForText(c, text), H: islandCompactHeight(scale), R: islandCompactRadius(scale)}, false, reduceMotion, now)
	}
}

// QueueFlash schedules a notice from an async goroutine to be applied via
// Flash or FlashPersistent on the next Step(c) frame.
func (is *CaramelIsland) QueueFlash(text string, dur time.Duration, persistent bool) {
	is.noticeMu.Lock()
	is.pendingNotice = &islandNotice{
		text:       text,
		dur:        dur,
		persistent: persistent,
	}
	is.noticeMu.Unlock()
}

// SetNoticePaused pauses or resumes active timed notices (e.g. on hover or
// keyboard focus) so users can read notices without them disappearing.
func (is *CaramelIsland) SetNoticePaused(c *ui.Context, paused bool) {
	if is.noticeText == "" || is.noticePersistent {
		is.noticePaused = false
		return
	}
	now := c.Now()
	if paused {
		if is.noticePaused {
			return
		}
		if !is.noticeUntil.IsZero() {
			rem := is.noticeUntil.Sub(now)
			if rem < 0 {
				rem = 0
			}
			is.noticeRemaining = rem
			is.noticeUntil = time.Time{}
		}
		is.noticePaused = true
		return
	}
	if !is.noticePaused {
		return
	}
	is.noticePaused = false
	if is.noticeRemaining <= 0 {
		is.noticeText = ""
		is.noticeUntil = time.Time{}
		if !is.expanded {
			is.To(is.bean, false, c.Preferences().ReduceMotion, now)
		}
		return
	}
	is.noticeUntil = now.Add(is.noticeRemaining)
	c.After(is.noticeRemaining + 40*time.Millisecond)
}

// DismissNotice clears any active or queued notice and restores the idle pill.
func (is *CaramelIsland) DismissNotice(c *ui.Context) {
	is.noticeMu.Lock()
	is.pendingNotice = nil
	is.noticeMu.Unlock()

	hadNotice := is.noticeText != ""
	is.noticeText = ""
	is.noticeUntil = time.Time{}
	is.noticeRemaining = 0
	is.noticePersistent = false
	is.noticePaused = false
	if hadNotice && !is.expanded && c != nil {
		is.To(is.bean, false, c.Preferences().ReduceMotion, c.Now())
	}
}

func clampExpandedIslandShape(winWidth, winHeight float32, desiredH float64) islandShape {
	w := math.Min(396, float64(winWidth-32))
	if w < 280 {
		w = 280
	}
	if winWidth > 40 && w > float64(winWidth-20) {
		w = float64(winWidth - 20)
	}
	h := desiredH
	if h < 168 {
		h = 168
	}
	if winHeight > 200 {
		if maxH := float64(winHeight - 32); h > maxH {
			h = maxH
		}
	}
	return islandShape{W: w, H: h, R: 32}
}

func (is *CaramelIsland) Toggle(c *ui.Context, winWidth float32) {
	is.ToggleWithSize(c, winWidth, 0, 168)
}

func (is *CaramelIsland) ToggleWithSize(c *ui.Context, winWidth, winHeight float32, desiredH float64) {
	now := c.Now()
	prefs := c.Preferences()
	rm := prefs.ReduceMotion
	scale := float64(normalizeTextScale(prefs.TextScale))
	_, winH := c.Size()
	if is.expanded {
		is.To(is.bean, false, rm, now)
	} else {
		goal := islandExpandedShape(scale, winWidth, winH)
		if desiredH > goal.H {
			goal = clampExpandedIslandShape(winWidth, winH, desiredH)
		}
		is.To(goal, true, rm, now)
	}
}

func (is *CaramelIsland) ResizeExpanded(c *ui.Context, winWidth, winHeight float32, desiredH float64) {
	if !is.expanded {
		return
	}
	scale := float64(normalizeTextScale(c.Preferences().TextScale))
	goal := islandExpandedShape(scale, winWidth, winHeight)
	if desiredH > goal.H {
		goal = clampExpandedIslandShape(winWidth, winHeight, desiredH)
	}
	if math.Abs(goal.W-is.final.W) < 2 && math.Abs(goal.H-is.final.H) < 2 {
		return
	}
	is.To(goal, true, c.Preferences().ReduceMotion, c.Now())
}

func (is *CaramelIsland) Collapse(c *ui.Context) {
	if !is.expanded {
		return
	}
	is.To(is.bean, false, c.Preferences().ReduceMotion, c.Now())
}

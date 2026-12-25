package main

import (
	"math"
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
	islandFadeWindowCompact    = 0.05
	islandFadeWindowExpanded   = 0.06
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

// CaramelIsland implements the floating top status capsule using three
// analytical damped springs (width, height, corner radius).
type CaramelIsland struct {
	bean     islandShape
	cur      islandShape
	vel      islandShape
	start    islandShape
	target   islandShape
	final    islandShape
	phase    islandPhase
	age      float64
	expanded bool

	inA      float64
	outA     float64
	lastTick time.Time

	// Transient pill message (e.g., copy confirmation or refresh status).
	noticeText  string
	noticeUntil time.Time
}

func newCaramelIsland() *CaramelIsland {
	bean := islandShape{W: 184, H: 34, R: 17}
	return &CaramelIsland{
		bean:   bean,
		cur:    bean,
		start:  bean,
		target: bean,
		final:  bean,
		phase:  islandStill,
		inA:    1,
	}
}

func (is *CaramelIsland) To(goal islandShape, open, reduceMotion bool, now time.Time) {
	is.final = goal
	is.expanded = open
	if reduceMotion {
		is.cur = goal
		is.vel = islandShape{}
		is.phase = islandStill
		is.inA = 1
		is.outA = 0
		is.lastTick = now
		return
	}
	is.inA = 0
	is.outA = 1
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
	if is.noticeText != "" && !is.noticeUntil.IsZero() && now.After(is.noticeUntil) {
		is.noticeText = ""
		if !is.expanded {
			is.To(is.bean, false, c.Preferences().ReduceMotion, now)
		}
	}
	if is.phase == islandStill {
		is.lastTick = now
		return
	}
	if c.Preferences().ReduceMotion {
		is.cur = is.final
		is.vel = islandShape{}
		is.inA = 1
		is.outA = 0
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
	fadeWindow := islandFadeWindowCompact
	if is.expanded {
		fadeWindow = islandFadeWindowExpanded
	}
	is.outA = math.Max(0, math.Min(1, 1-is.age/fadeWindow))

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
	is.outA = 0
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

func (is *CaramelIsland) Flash(c *ui.Context, text string, dur time.Duration, reduceMotion bool) {
	now := c.Now()
	is.noticeText = text
	is.noticeUntil = now.Add(dur)
	if !is.expanded {
		winW, _ := c.Size()
		w := islandFlashWidth(text, float64(winW))
		is.To(islandShape{W: w, H: 34, R: 17}, false, reduceMotion, now)
	}
	c.After(dur + 40*time.Millisecond)
}

func (is *CaramelIsland) Toggle(c *ui.Context, winWidth float32) {
	now := c.Now()
	rm := c.Preferences().ReduceMotion
	if is.expanded {
		is.To(is.bean, false, rm, now)
	} else {
		w := clampIslandWidth(396, 280, 396, float64(winWidth))
		is.To(islandShape{W: w, H: 168, R: 32}, true, rm, now)
	}
}

func (is *CaramelIsland) Collapse(c *ui.Context) {
	if !is.expanded {
		return
	}
	is.To(is.bean, false, c.Preferences().ReduceMotion, c.Now())
}

package main

import "github.com/egoist/mygo/ui"

// applyFocusable enables keyboard focus, Enter/Space activation, and a visible
// high-contrast Caramel focus ring on custom interactive elements.
func applyFocusable(el ui.Element, pal Palette) ui.Element {
	return el.Focusable().FocusRingColor(pal.FocusRing).FocusRingOffset(2)
}

func focusableButtonRow(c *ui.Context, pal Palette, label string) ui.Element {
	return applyFocusable(ui.Row(c), pal).
		Cursor(ui.CursorPointer).
		Role(ui.RoleButton).
		Label(label)
}

func focusableButtonColumn(c *ui.Context, pal Palette, label string) ui.Element {
	return applyFocusable(ui.Column(c), pal).
		Cursor(ui.CursorPointer).
		Role(ui.RoleButton).
		Label(label)
}

func focusableButtonBox(c *ui.Context, pal Palette, label string) ui.Element {
	return applyFocusable(ui.Box(c), pal).
		Cursor(ui.CursorPointer).
		Role(ui.RoleButton).
		Label(label)
}

// overlayFocusManager tracks trigger handles for overlays (detail sheet,
// context menu, and expanded Caramel Island) and restores focus to the
// triggering control once the overlay closes.
type overlayFocusManager struct {
	islandHandle   ui.Handle
	pkgHandles     map[string]*ui.Handle
	optionHandles  map[string]*ui.Handle
	restoreTarget  *ui.Handle
	pendingRestore *ui.Handle
}

func newOverlayFocusManager() *overlayFocusManager {
	return &overlayFocusManager{
		pkgHandles:    make(map[string]*ui.Handle),
		optionHandles: make(map[string]*ui.Handle),
	}
}

func (m *overlayFocusManager) packageHandle(pname string) *ui.Handle {
	h, ok := m.pkgHandles[pname]
	if !ok {
		h = &ui.Handle{}
		m.pkgHandles[pname] = h
	}
	return h
}

func (m *overlayFocusManager) optionHandle(key string) *ui.Handle {
	h, ok := m.optionHandles[key]
	if !ok {
		h = &ui.Handle{}
		m.optionHandles[key] = h
	}
	return h
}

// capture records the trigger control handle before opening an overlay.
func (m *overlayFocusManager) capture(trigger *ui.Handle) {
	m.restoreTarget = trigger
	m.pendingRestore = nil
}

// scheduleRestore queues focus restoration for the next pass after the modal
// overlay is no longer mounted.
func (m *overlayFocusManager) scheduleRestore(c *ui.Context) {
	if m.restoreTarget == nil {
		return
	}
	m.pendingRestore = m.restoreTarget
	m.restoreTarget = nil
	if c != nil {
		c.Invalidate()
	}
}

// flushRestore applies any queued focus restoration once all overlays are closed.
func (m *overlayFocusManager) flushRestore(c *ui.Context, overlayOpen bool) {
	if overlayOpen || m.pendingRestore == nil {
		return
	}
	target := m.pendingRestore
	m.pendingRestore = nil
	target.RequestFocus(c)
}

// visiblePackages flattens visible packages from filtered sections in display order.
func visiblePackages(sections []Section) []Package {
	total := 0
	for _, sec := range sections {
		total += len(sec.Items)
	}
	if total == 0 {
		return nil
	}
	out := make([]Package, 0, total)
	for _, sec := range sections {
		out = append(out, sec.Items...)
	}
	return out
}

// stepPackageFocus moves keyboard focus forward (delta > 0) or backward
// (delta < 0) across visible package cards, clamping at list bounds.
func (m *overlayFocusManager) stepPackageFocus(c *ui.Context, sections []Section, delta int) bool {
	pkgs := visiblePackages(sections)
	if len(pkgs) == 0 || delta == 0 {
		return false
	}
	curIdx := -1
	for i, pkg := range pkgs {
		if h, ok := m.pkgHandles[pkg.Pname]; ok && h.Focused(c) {
			curIdx = i
			break
		}
	}
	var nextIdx int
	if curIdx < 0 {
		if delta > 0 {
			nextIdx = 0
		} else {
			nextIdx = len(pkgs) - 1
		}
	} else {
		nextIdx = curIdx + delta
		if nextIdx < 0 {
			nextIdx = 0
		} else if nextIdx >= len(pkgs) {
			nextIdx = len(pkgs) - 1
		}
	}
	m.packageHandle(pkgs[nextIdx].Pname).RequestFocus(c)
	return true
}

// focusFirstPackage moves keyboard focus to the first visible package card.
func (m *overlayFocusManager) focusFirstPackage(c *ui.Context, sections []Section) bool {
	pkgs := visiblePackages(sections)
	if len(pkgs) == 0 {
		return false
	}
	m.packageHandle(pkgs[0].Pname).RequestFocus(c)
	return true
}

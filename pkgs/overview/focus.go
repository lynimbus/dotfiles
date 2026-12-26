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
	restoreTarget  *ui.Handle
	pendingRestore *ui.Handle
}

func newOverlayFocusManager() *overlayFocusManager {
	return &overlayFocusManager{
		pkgHandles: make(map[string]*ui.Handle),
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

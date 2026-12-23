package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func mustTestApp(tb testing.TB) *OverviewApp {
	tb.Helper()
	tr, err := loadI18n()
	if err != nil {
		tb.Fatalf("loadI18n: %v", err)
	}
	snap, err := parseSnapshot(embeddedSnapshot)
	if err != nil {
		tb.Fatalf("parseSnapshot: %v", err)
	}
	app := newOverviewApp(snap, tr, "", time.Time{}, false, false)
	tb.Cleanup(app.icons.Close)
	return app
}

func mustTestAppFromSnapshot(tb testing.TB, path string) *OverviewApp {
	tb.Helper()
	tr, err := loadI18n()
	if err != nil {
		tb.Fatalf("loadI18n: %v", err)
	}
	initial, err := loadInitialSnapshot(path)
	if err != nil {
		tb.Fatalf("loadInitialSnapshot: %v", err)
	}
	app := newOverviewApp(initial.snap, tr, "", initial.modTime, initial.live, false)
	tb.Cleanup(app.icons.Close)
	return app
}

func newReducedMotionTester(app *OverviewApp, w, h int) *ui.Tester {
	return ui.NewTesterWith(app.view, w, h, ui.TesterOptions{
		Preferences: ui.Preferences{ReduceMotion: true},
	})
}

func waitDone(tb testing.TB, done <-chan struct{}, timeout time.Duration, label string) {
	tb.Helper()
	select {
	case <-done:
	case <-time.After(timeout):
		tb.Fatalf("%s did not finish", label)
	}
}

func wrapShellSectionSnapshot(meta Meta, items []Package) *Snapshot {
	return &Snapshot{
		Meta: meta,
		Sections: []Section{
			{ID: "shell", Label: "Shell & CLI", Items: items},
		},
	}
}

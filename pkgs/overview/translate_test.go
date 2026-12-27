package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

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
	waitDone(t, done, 2*time.Second, "background refresh")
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
	app.snap = wrapShellSectionSnapshot(app.snap.Meta, []Package{pkg})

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
	waitDone(t, done, 2*time.Second, "background translation")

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
	app.snap = wrapShellSectionSnapshot(app.snap.Meta, pkgs)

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
	waitDone(t, done, 3*time.Second, "parallel translation")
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
	app.snap = wrapShellSectionSnapshot(app.snap.Meta, pkgs)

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
	waitDone(t, done, 2*time.Second, "translation after per-item timeouts")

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
	app.snap = wrapShellSectionSnapshot(app.snap.Meta, pkgs)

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
	waitDone(t, done, 2*time.Second, "translation abort on connection refused")

	if got := calls.Load(); got == 0 || got > defaultHyMTConcurrency+1 {
		t.Fatalf("expected fast abort after at most %d calls, got %d", defaultHyMTConcurrency+1, got)
	}
	if app.translateErr == "" {
		t.Fatalf("expected translateErr to be recorded on connection refused")
	}
}

func TestTranslationProgressErrorAndRetryInCaramelIsland(t *testing.T) {
	app := mustTestApp(t)
	pkgs := makeSyntheticPackages(3)
	app.snap = wrapShellSectionSnapshot(app.snap.Meta, pkgs)
	tt := newReducedMotionTester(app, 1280, 900)

	// Verify progress state renders in collapsed and expanded Caramel Island while translating.
	app.translating = true
	app.translateDone = 1
	app.translateTotal = 3
	tt.Frame()

	progressText := app.t("island.translating", map[string]any{"done": 1, "total": 3})
	if !tt.HasText(progressText) {
		t.Fatalf("expected collapsed Caramel Island to render translation progress %q", progressText)
	}
	app.translating = false

	// Simulate transport failure and verify Caramel Island shows failure state and Retry button.
	done := make(chan struct{}, 2)
	shouldFail := true
	app.translateFunc = func(ctx context.Context, text string) (string, error) {
		if shouldFail {
			return "", &url.Error{
				Op:  "Post",
				URL: defaultHyMTEndpoint,
				Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED},
			}
		}
		return "已翻译:" + text, nil
	}
	app.onTranslateDone = func() {
		done <- struct{}{}
	}

	app.triggerTranslateMissing()
	waitDone(t, done, 2*time.Second, "translation transport failure")
	tt.Frame()

	if app.translateErr == "" {
		t.Fatalf("expected translateErr set after transport outage")
	}
	failText := app.t("island.translateFailed", nil)
	if !tt.HasText(failText) {
		t.Fatalf("expected collapsed Caramel Island to show %q", failText)
	}

	// Expand Caramel Island and click Retry translate.
	failIslandLabel := app.t("island.label", map[string]any{"host": app.snap.Meta.Hostname}) + " — " + failText
	if err := tt.Click(failIslandLabel); err != nil {
		t.Fatalf("click island with translation error: %v", err)
	}
	if !tt.HasText(app.t("island.retryTranslate", nil)) {
		t.Fatalf("expected Retry translate button in expanded Caramel Island")
	}

	shouldFail = false
	if err := tt.Click(app.t("island.retryTranslate", nil)); err != nil {
		t.Fatalf("click Retry translate button: %v", err)
	}
	waitDone(t, done, 2*time.Second, "translation retry success")
	tt.Frame()

	if app.translateErr != "" {
		t.Fatalf("expected translateErr cleared after successful retry, got %q", app.translateErr)
	}
	if app.translateDone != len(pkgs) || app.translateTotal != len(pkgs) {
		t.Fatalf("expected translate progress %d/%d, got %d/%d",
			len(pkgs), len(pkgs), app.translateDone, app.translateTotal)
	}
	for _, pkg := range pkgs {
		want := "已翻译:" + *pkg.Description
		if got := app.describe(pkg); got != want {
			t.Fatalf("pkg %s: expected %q after retry, got %q", pkg.Pname, want, got)
		}
	}

	// Switching to English resets translation state.
	app.translateErr = "stale error"
	app.setLocale("en")
	if app.translateErr != "" || app.translateDone != 0 || app.translateTotal != 0 {
		t.Fatalf("expected setLocale(en) to reset translation state, got err=%q %d/%d",
			app.translateErr, app.translateDone, app.translateTotal)
	}
}

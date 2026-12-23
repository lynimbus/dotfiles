package main

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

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
	waitDone(t, done, 2*time.Second, "background refresh")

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

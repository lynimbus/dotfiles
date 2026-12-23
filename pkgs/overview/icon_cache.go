package main

import (
	"os"
	"strings"
	"sync"

	"github.com/egoist/mygo/ui"
)

const (
	defaultIconWorkers  = 4
	iconNotifyBatchSize = 4
)

// IconCache decodes PNG and SVG icons from Nix store paths asynchronously on a
// bounded worker pool and reuses the decoded handles across frames.
type IconCache struct {
	mu               sync.RWMutex
	cond             *sync.Cond
	idleCond         *sync.Cond
	items            map[string]ui.ImageSource
	pending          map[string]struct{}
	queue            []string
	workers          int
	maxWorkers       int
	closed           bool
	readySinceNotify int
	notifying        int
	onReady          func()
	decodeFunc       func(string) ui.ImageSource
	workerWG         sync.WaitGroup
}

func newIconCache(onReady func()) *IconCache {
	ic := &IconCache{
		items:      make(map[string]ui.ImageSource),
		pending:    make(map[string]struct{}),
		maxWorkers: defaultIconWorkers,
		onReady:    onReady,
		decodeFunc: decodeIconFile,
	}
	ic.cond = sync.NewCond(&ic.mu)
	ic.idleCond = sync.NewCond(&ic.mu)
	return ic
}

// Get returns the cached icon immediately without blocking the UI thread. On a
// cache miss, it enqueues the path once for background decoding and returns nil.
func (ic *IconCache) Get(path string) ui.ImageSource {
	if path == "" {
		return nil
	}
	ic.mu.RLock()
	if img, ok := ic.items[path]; ok {
		ic.mu.RUnlock()
		return img
	}
	_, inFlight := ic.pending[path]
	closed := ic.closed
	ic.mu.RUnlock()
	if inFlight || closed {
		return nil
	}

	ic.mu.Lock()
	if img, ok := ic.items[path]; ok {
		ic.mu.Unlock()
		return img
	}
	if !ic.closed {
		if _, inFlight := ic.pending[path]; !inFlight {
			ic.pending[path] = struct{}{}
			ic.queue = append(ic.queue, path)
			ic.ensureWorkersLocked()
			ic.cond.Signal()
		}
	}
	ic.mu.Unlock()
	return nil
}

// Prewarm enqueues all unique non-empty icon paths that are not yet cached or
// already pending so they decode in the background.
func (ic *IconCache) Prewarm(paths []string) {
	if len(paths) == 0 {
		return
	}
	ic.mu.Lock()
	if ic.closed {
		ic.mu.Unlock()
		return
	}
	added := 0
	for _, p := range paths {
		if p == "" {
			continue
		}
		if _, ok := ic.items[p]; ok {
			continue
		}
		if _, inFlight := ic.pending[p]; inFlight {
			continue
		}
		ic.pending[p] = struct{}{}
		ic.queue = append(ic.queue, p)
		added++
	}
	if added > 0 {
		ic.ensureWorkersLocked()
		ic.cond.Broadcast()
	}
	ic.mu.Unlock()
}

// Wait blocks until all queued and in-flight icon decodes (and their onReady
// callbacks) have completed.
func (ic *IconCache) Wait() {
	ic.mu.Lock()
	for len(ic.pending) > 0 || ic.notifying > 0 {
		ic.idleCond.Wait()
	}
	ic.mu.Unlock()
}

// Close stops background workers and waits for them to exit cleanly.
func (ic *IconCache) Close() {
	ic.mu.Lock()
	if ic.closed {
		ic.mu.Unlock()
		return
	}
	ic.closed = true
	for _, p := range ic.queue {
		delete(ic.pending, p)
	}
	ic.queue = nil
	ic.cond.Broadcast()
	ic.signalIdleLocked()
	ic.mu.Unlock()
	ic.workerWG.Wait()
}

func (ic *IconCache) signalIdleLocked() {
	if len(ic.pending) == 0 && ic.notifying == 0 {
		ic.idleCond.Broadcast()
	}
}

func (ic *IconCache) ensureWorkersLocked() {
	target := ic.maxWorkers
	if target <= 0 {
		target = 1
	}
	if len(ic.pending) < target {
		target = len(ic.pending)
	}
	for ic.workers < target {
		ic.workers++
		ic.workerWG.Add(1)
		go ic.worker()
	}
}

func (ic *IconCache) dequeueLocked() (string, func(string) ui.ImageSource, bool) {
	for !ic.closed && len(ic.queue) == 0 {
		ic.cond.Wait()
	}
	if ic.closed {
		return "", nil, false
	}
	path := ic.queue[0]
	ic.queue[0] = ""
	ic.queue = ic.queue[1:]
	if len(ic.queue) == 0 {
		ic.queue = nil
	}
	return path, ic.decodeFunc, true
}

func (ic *IconCache) recordDecode(path string, img ui.ImageSource) func() {
	var notify func()
	ic.mu.Lock()
	ic.items[path] = img
	delete(ic.pending, path)
	if !ic.closed {
		if img != nil {
			ic.readySinceNotify++
		}
		if ic.readySinceNotify >= iconNotifyBatchSize || (len(ic.pending) == 0 && ic.readySinceNotify > 0) {
			ic.readySinceNotify = 0
			notify = ic.onReady
		}
	}
	if notify != nil {
		ic.notifying++
	} else {
		ic.signalIdleLocked()
	}
	ic.mu.Unlock()
	return notify
}

func (ic *IconCache) worker() {
	defer ic.workerWG.Done()
	for {
		ic.mu.Lock()
		path, decode, ok := ic.dequeueLocked()
		ic.mu.Unlock()
		if !ok {
			return
		}

		img := decode(path)
		notify := ic.recordDecode(path, img)
		if notify == nil {
			continue
		}

		notify()
		ic.mu.Lock()
		ic.notifying--
		ic.signalIdleLocked()
		ic.mu.Unlock()
	}
}

func snapshotIconPaths(snap *Snapshot) []string {
	if snap == nil {
		return nil
	}
	var paths []string
	for _, sec := range snap.Sections {
		for _, pkg := range sec.Items {
			if p := strVal(pkg.Icon); p != "" {
				paths = append(paths, p)
			}
		}
	}
	return paths
}

func decodeIconFile(path string) ui.ImageSource {
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return nil
	}
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".svg") {
		svg, err := ui.ParseSVG(raw)
		if err != nil {
			return nil
		}
		return svg
	}
	bmp, err := ui.DecodeBitmap(raw)
	if err != nil {
		// Some hicolor icons carry an SVG without an .svg extension.
		if svg, serr := ui.ParseSVG(raw); serr == nil {
			return svg
		}
		return nil
	}
	return bmp
}

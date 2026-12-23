package main

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

//go:embed snapshot.json
var embeddedSnapshot []byte

//go:embed icon.svg
var embeddedAppIcon []byte

//go:embed i18n/*.json
var embeddedI18n embed.FS

// Snapshot matches the JSON emitted by `nix eval --json -f pkgs/overview/data.nix`.
type Snapshot struct {
	Meta      Meta              `json:"meta"`
	Sections  []Section         `json:"sections"`
	Total     int               `json:"total"`
	Core      CoreConfig        `json:"core"`
	Programs  Programs          `json:"programs"`
	Desktop   DesktopConfig     `json:"desktop"`
	AI        AIConfig          `json:"ai"`
	Network   NetworkConfig     `json:"network"`
	Gaming    GamingConfig      `json:"gaming"`
	Media     MediaConfig       `json:"media"`
	Toolchain map[string]string `json:"toolchain"`
}

type CoreConfig struct {
	Kernel     string `json:"kernel"`
	Bootloader string `json:"bootloader"`
	Timezone   string `json:"timezone"`
	Locale     string `json:"locale"`
	EtcOverlay bool   `json:"etcOverlay"`
	ZramSwap   bool   `json:"zramSwap"`
	NixLd      bool   `json:"nixLd"`
	Comma      bool   `json:"comma"`
	Nh         bool   `json:"nh"`
}

type Meta struct {
	Hostname       string `json:"hostname"`
	System         string `json:"system"`
	StateVersion   string `json:"stateVersion"`
	NixpkgsRev     string `json:"nixpkgsRev"`
	HomeManagerRev string `json:"homeManagerRev"`
	PackageCount   int    `json:"packageCount"`
	LocalCount     int    `json:"localCount"`
}

type Section struct {
	ID    string    `json:"id"`
	Label string    `json:"label"`
	Items []Package `json:"items"`
}

type Package struct {
	Pname       string   `json:"pname"`
	Version     *string  `json:"version"`
	Description *string  `json:"description"`
	Homepage    *string  `json:"homepage"`
	License     []string `json:"license"`
	Local       bool     `json:"local"`
	Section     string   `json:"section"`
	Module      *string  `json:"module"`
	Icon        *string  `json:"icon"`
}

type Programs struct {
	Fish    FishConfig    `json:"fish"`
	Git     GitConfig     `json:"git"`
	Jujutsu JujutsuConfig `json:"jujutsu"`
	SSH     SSHConfig     `json:"ssh"`
	Ghostty GhosttyConfig `json:"ghostty"`
	Zoxide  ZoxideConfig  `json:"zoxide"`
	Direnv  DirenvConfig  `json:"direnv"`
}

type FishConfig struct {
	Enable               bool              `json:"enable"`
	Aliases              map[string]string `json:"aliases"`
	InteractiveShellInit string            `json:"interactiveShellInit"`
}

type GitConfig struct {
	Enable   bool           `json:"enable"`
	Settings map[string]any `json:"settings"`
}

type JujutsuConfig struct {
	Enable   bool           `json:"enable"`
	Settings map[string]any `json:"settings"`
}

type SSHConfig struct {
	Enable bool     `json:"enable"`
	Hosts  []string `json:"hosts"`
}

type GhosttyConfig struct {
	Enable   bool           `json:"enable"`
	Settings map[string]any `json:"settings"`
}

type ZoxideConfig struct {
	Enable  bool     `json:"enable"`
	Options []string `json:"options"`
}

type DirenvConfig struct {
	Enable    bool `json:"enable"`
	NixDirenv bool `json:"nixDirenv"`
}

type DesktopConfig struct {
	WindowManagers   []WindowManager   `json:"windowManagers"`
	Shell            string            `json:"shell"`
	Greeter          string            `json:"greeter"`
	SessionVariables map[string]string `json:"sessionVariables"`
	UserServices     []string          `json:"userServices"`
	UserTimers       []string          `json:"userTimers"`
	InputMethod      string            `json:"inputMethod"`
	Fonts            []string          `json:"fonts"`
}

type AIConfig struct {
	Docker bool `json:"docker"`
	HyMt2  bool `json:"hyMt2"`
}

type NetworkConfig struct {
	NetworkManager bool `json:"networkManager"`
	SingBox        bool `json:"singBox"`
	OpenSSH        bool `json:"openssh"`
}

type GamingConfig struct {
	Steam        bool `json:"steam"`
	Gamescope    bool `json:"gamescope"`
	Gamemode     bool `json:"gamemode"`
	Ntsync       bool `json:"ntsync"`
	DynamicBoost bool `json:"dynamicBoost"`
}

type MediaConfig struct {
	Pipewire bool `json:"pipewire"`
	RNNoise  bool `json:"rnnoise"`
	Mpv      bool `json:"mpv"`
}

type WindowManager struct {
	Name   string `json:"name"`
	Enable bool   `json:"enable"`
	Mode   string `json:"mode"`
}

func parseSnapshot(raw []byte) (*Snapshot, error) {
	var s Snapshot
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, err
	}
	if s.Meta.Hostname == "" {
		return nil, errors.New("snapshot missing meta.hostname")
	}
	return &s, nil
}

func snapshotCachePath() string {
	dir, err := os.UserCacheDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, "overview", "snapshot.json")
}

// loadInitialSnapshot returns the best available snapshot immediately without
// blocking startup on `nix eval`. If dataPath is set it is read exclusively;
// otherwise a newer cached live refresh wins over the embedded build snapshot.
func loadInitialSnapshot(dataPath string) (*Snapshot, time.Time, bool, error) {
	if dataPath != "" {
		raw, err := os.ReadFile(dataPath)
		if err != nil {
			return nil, time.Time{}, false, err
		}
		snap, err := parseSnapshot(raw)
		if err != nil {
			return nil, time.Time{}, false, err
		}
		info, _ := os.Stat(dataPath)
		var mod time.Time
		if info != nil {
			mod = info.ModTime()
		}
		return snap, mod, true, nil
	}

	if cachePath := snapshotCachePath(); cachePath != "" {
		if raw, err := os.ReadFile(cachePath); err == nil {
			if snap, err := parseSnapshot(raw); err == nil {
				info, _ := os.Stat(cachePath)
				var mod time.Time
				if info != nil {
					mod = info.ModTime()
				}
				return snap, mod, true, nil
			}
		}
	}

	snap, err := parseSnapshot(embeddedSnapshot)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	return snap, time.Time{}, false, nil
}

// resolveRepoRoot locates the dotfiles repository holding pkgs/overview/data.nix.
func resolveRepoRoot(explicit, builtIn string) string {
	candidates := []string{explicit}
	if builtIn != "" {
		candidates = append(candidates, builtIn)
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, "dotfiles"))
	}
	for _, dir := range candidates {
		if dir == "" {
			continue
		}
		if st, err := os.Stat(filepath.Join(dir, "pkgs", "overview", "data.nix")); err == nil && !st.IsDir() {
			return dir
		}
	}
	return builtIn
}

func writeSnapshotCache(cachePath string, raw []byte) error {
	cacheDir := filepath.Dir(cachePath)
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return err
	}
	_ = os.Chmod(cacheDir, 0o700)

	payload := raw
	var pretty bytes.Buffer
	if json.Indent(&pretty, raw, "", "  ") == nil {
		payload = pretty.Bytes()
	}

	tmp, err := os.CreateTemp(cacheDir, "snapshot-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(payload); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, cachePath); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// evalFlakeSnapshot runs `nix eval --json -f pkgs/overview/data.nix` inside
// repoRoot, validates the JSON, and persists it to the user cache.
func evalFlakeSnapshot(ctx context.Context, repoRoot string) (*Snapshot, error) {
	dataNix := filepath.Join(repoRoot, "pkgs", "overview", "data.nix")
	if _, err := os.Stat(dataNix); err != nil {
		return nil, fmt.Errorf("cannot locate %s: %w", dataNix, err)
	}
	cmd := exec.CommandContext(ctx, "nix", "eval", "--json", "-f", dataNix)
	cmd.Dir = repoRoot
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg != "" {
			return nil, fmt.Errorf("%v: %s", err, msg)
		}
		return nil, err
	}
	snap, err := parseSnapshot(out)
	if err != nil {
		return nil, err
	}
	if cachePath := snapshotCachePath(); cachePath != "" {
		_ = writeSnapshotCache(cachePath, out)
	}
	return snap, nil
}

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
	if len(ic.pending) == 0 && ic.notifying == 0 {
		ic.idleCond.Broadcast()
	}
	ic.mu.Unlock()
	ic.workerWG.Wait()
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

func (ic *IconCache) worker() {
	defer ic.workerWG.Done()
	for {
		ic.mu.Lock()
		for !ic.closed && len(ic.queue) == 0 {
			ic.cond.Wait()
		}
		if ic.closed {
			ic.mu.Unlock()
			return
		}
		path := ic.queue[0]
		ic.queue[0] = ""
		ic.queue = ic.queue[1:]
		if len(ic.queue) == 0 {
			ic.queue = nil
		}
		decode := ic.decodeFunc
		ic.mu.Unlock()

		img := decode(path)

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
		} else if len(ic.pending) == 0 && ic.notifying == 0 {
			ic.idleCond.Broadcast()
		}
		ic.mu.Unlock()

		if notify != nil {
			notify()
			ic.mu.Lock()
			ic.notifying--
			if len(ic.pending) == 0 && ic.notifying == 0 {
				ic.idleCond.Broadcast()
			}
			ic.mu.Unlock()
		}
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

var nixStoreRe = regexp.MustCompile(`/nix/store/[a-z0-9]{32}-([^/\s"']+)`)

// prettyPath shortens Nix store paths to their human-readable name-version
// suffix while callers keep the full path for tooltips or copy actions.
func prettyPath(text string) string {
	return nixStoreRe.ReplaceAllString(text, "$1")
}

func strVal(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func trimHomepage(url string) string {
	s := strings.TrimPrefix(url, "https://")
	s = strings.TrimPrefix(s, "http://")
	return strings.TrimSuffix(s, "/")
}

// isSafeHomepageURL returns true only for absolute http/https URLs with a non-empty host.
func isSafeHomepageURL(raw string) bool {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return false
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return false
	}
	return u.Host != "" && u.Hostname() != ""
}

func monogramFor(pname string) string {
	var b strings.Builder
	for _, r := range pname {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			if b.Len() >= 2 {
				break
			}
		}
	}
	if b.Len() == 0 {
		return "?"
	}
	return strings.ToUpper(b.String())
}

func dedentCode(text string) (string, int) {
	s := strings.TrimLeft(text, " \t\r\n")
	// Preserve first line's leading indentation if the raw block started with newline + spaces.
	raw := strings.TrimRight(text, " \t\r\n")
	raw = strings.TrimPrefix(raw, "\n")
	raw = strings.TrimPrefix(raw, "\r\n")
	if raw == "" {
		return s, 0
	}
	lines := strings.Split(raw, "\n")
	minIndent := -1
	for _, ln := range lines {
		if strings.TrimSpace(ln) == "" {
			continue
		}
		indent := 0
		for indent < len(ln) && (ln[indent] == ' ' || ln[indent] == '\t') {
			indent++
		}
		if minIndent < 0 || indent < minIndent {
			minIndent = indent
		}
	}
	if minIndent > 0 {
		for i, ln := range lines {
			if len(ln) >= minIndent {
				lines[i] = ln[minIndent:]
			} else {
				lines[i] = strings.TrimLeft(ln, " \t")
			}
		}
	}
	return strings.Join(lines, "\n"), len(lines)
}

func sortedMapKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

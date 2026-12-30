package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

//go:embed snapshot.json
var embeddedSnapshot []byte

// Snapshot matches the JSON emitted by `nix eval --json -f pkgs/overview/data.nix`.
type Snapshot struct {
	Meta       Meta                  `json:"meta"`
	Sections   []Section             `json:"sections"`
	Total      int                   `json:"total"`
	OptionMeta map[string]OptionMeta `json:"optionMeta,omitempty"`
	Core       CoreConfig            `json:"core"`
	Programs   Programs              `json:"programs"`
	Desktop    DesktopConfig         `json:"desktop"`
	AI         AIConfig              `json:"ai"`
	Network    NetworkConfig         `json:"network"`
	Gaming     GamingConfig          `json:"gaming"`
	Media      MediaConfig           `json:"media"`
	Toolchain  map[string]string     `json:"toolchain"`
}

type OptionMeta struct {
	Path        string `json:"path"`
	Scope       string `json:"scope"`
	Type        string `json:"type"`
	Default     string `json:"default"`
	Description string `json:"description"`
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
	NixpkgsFullRev string `json:"nixpkgsFullRev"`
	HomeManagerRev string `json:"homeManagerRev"`
	PackageCount   int    `json:"packageCount"`
	LocalCount     int    `json:"localCount"`
	SystemCount    int    `json:"systemCount,omitempty"`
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
	Scope       string   `json:"scope,omitempty"`
	Section     string   `json:"section"`
	Module      *string  `json:"module"`
	Icon        *string  `json:"icon"`
	Position    *string  `json:"position"`
	MainProgram *string  `json:"mainProgram"`
	Programs    []string `json:"programs"`
	DesktopID   *string  `json:"desktopId,omitempty"`
}

const (
	scopeAll    = "all"
	scopeHome   = "home"
	scopeSystem = "system"
	scopeBoth   = "both"
)

func effectiveScope(pkg Package) string {
	switch pkg.Scope {
	case scopeHome, scopeSystem, scopeBoth:
		return pkg.Scope
	default:
		return scopeHome
	}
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

type initialSnapshot struct {
	snap    *Snapshot
	modTime time.Time
	live    bool
}

func readSnapshotFile(path string) (initialSnapshot, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return initialSnapshot{}, err
	}
	snap, err := parseSnapshot(raw)
	if err != nil {
		return initialSnapshot{}, err
	}
	var mod time.Time
	if info, err := os.Stat(path); err == nil && info != nil {
		mod = info.ModTime()
	}
	return initialSnapshot{snap: snap, modTime: mod, live: true}, nil
}

// loadInitialSnapshot returns the best available snapshot immediately without
// blocking startup on `nix eval`. If dataPath is set it is read exclusively;
// otherwise a newer cached live refresh wins over the embedded build snapshot.
func loadInitialSnapshot(dataPath string) (initialSnapshot, error) {
	if dataPath != "" {
		return readSnapshotFile(dataPath)
	}

	if cachePath := snapshotCachePath(); cachePath != "" {
		if res, err := readSnapshotFile(cachePath); err == nil {
			return res, nil
		}
	}

	snap, err := parseSnapshot(embeddedSnapshot)
	if err != nil {
		return initialSnapshot{}, err
	}
	return initialSnapshot{snap: snap}, nil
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

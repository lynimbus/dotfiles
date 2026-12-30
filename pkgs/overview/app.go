package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"math"
	"net/url"
	"os/exec"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type activeView string

const (
	viewOverview activeView = "overview"
	viewSettings activeView = "settings"
)

type settingTag struct {
	raw    string
	pretty string
}

type settingRow struct {
	Key   string
	Value any

	// Precomputed display and search fields (populated once per cached panel).
	empty       bool
	label       string
	haystack    string
	codeBody    string
	codeLines   int
	tags        []settingTag
	scalarRaw   string
	scalarText  string
	optionPath  string
	scope       string
	optionType  string
	defaultVal  string
	description string
	snippet     string
	panelTag    string
}

type codeValue struct {
	Code string
}

type settingPanel struct {
	Scenario string
	Key      string
	Rows     []settingRow

	// Precomputed header and search fields.
	title         string
	tag           string
	scenarioLabel string
	headHay       string
	nonEmptyRows  []settingRow
}

type pkgKey struct {
	section string
	pname   string
}

type pkgIndexEntry struct {
	desc            string
	fields          pkgSearchFields
	licenseText     string
	trimmedHomepage string
}

type pkgIndexCache struct {
	snap        *Snapshot
	locale      string
	autoDescVer uint64
	sections    [][]pkgIndexEntry
	entryByKey  map[pkgKey]pkgIndexEntry
}

type overviewRowKind uint8

const (
	overviewRowHeader overviewRowKind = iota
	overviewRowTiles
	overviewRowEmpty
	overviewRowSectionHeader
	overviewRowPackageChunk
	overviewRowFooter
)

type overviewRow struct {
	kind         overviewRowKind
	key          string
	sectionID    string
	sectionIdx   int
	sectionCount int
	pkgs         []Package
}

type pkgFilterCacheKey struct {
	snap        *Snapshot
	locale      string
	autoDescVer uint64
	sectionID   string
	query       string
	localOnly   bool
	scopeFilter string
	sortMode    SortMode
}

type overviewRowsCache struct {
	valid bool
	key   pkgFilterCacheKey
	cols  int
	rows  []overviewRow
}

type filteredSectionsCache struct {
	valid    bool
	key      pkgFilterCacheKey
	sections []Section
	shown    int
}

type scenarioPkgCountsCache struct {
	valid       bool
	snap        *Snapshot
	locale      string
	autoDescVer uint64
	query       string
	localOnly   bool
	scopeFilter string
	total       int
	bySection   map[string]int
}

type scenarioSetCountsCache struct {
	valid     bool
	snap      *Snapshot
	locale    string
	query     string
	total     int
	bySection map[string]int
}

type settingsPanelsCache struct {
	snap   *Snapshot
	locale string
	panels []settingPanel
	counts map[string]int
}

type filteredSettingsCache struct {
	valid     bool
	snap      *Snapshot
	locale    string
	sectionID string
	query     string
	panels    []settingPanel
}

// OverviewApp holds all persistent state of the MyGo native overview app.
type OverviewApp struct {
	winMu      sync.RWMutex
	viewMu     sync.Mutex
	win        *mygo.Window
	snap       *Snapshot
	tr         *I18n
	icons      *IconCache
	repoRoot   string
	appIconSVG *ui.SVG

	locale      string
	themeMode   ThemeMode
	sortMode    SortMode
	viewMode    activeView
	sectionID   string // "" means all sections
	query       string
	lastQuery   string
	localOnly   bool
	scopeFilter string // "" or "all", "home", "system"

	// Live refresh & translation state
	refreshing                bool
	refreshErr                string
	refreshErrDismissed       bool
	refreshedAt               time.Time
	snapshotLive              bool
	keepNoticesOpen           bool
	disableSingleKeyShortcuts bool
	translating               bool
	translateDone             int
	translateTotal            int
	translateErr              string

	// Interactive widgets & scroll state
	mainScroll            ui.ScrollState
	overviewList          ui.ListState
	sideScroll            ui.ScrollState
	islandScroll          ui.ScrollState
	sheetScroll           ui.ScrollState
	searchHandle          ui.Handle
	overlayFocus          *overlayFocusManager
	fishCodeOpen          bool
	selectedPkg           *Package
	sheetOpenAt           time.Time
	sheetProgramsExpanded bool
	selectedOption        *settingRow
	optionSheetOpenAt     time.Time
	menuPkg               *Package
	menuOpenAt            time.Time
	menuX, menuY          float32
	lastWinTitle          string
	persistPrefs          bool

	// Caramel Pudding motion controllers
	island       *CaramelIsland
	viewCaramel  *CaramelGroup
	langCaramel  *CaramelGroup
	shelfCaramel *CaramelGroup

	// Memoized per-frame caches
	cachedTheme        *ui.Theme
	cachedPal          Palette
	cachedThemeDark    bool
	cachedTextScale    float32
	cachedHighContrast bool
	pkgIndex           pkgIndexCache
	filteredSecCache   filteredSectionsCache
	overviewRowCache   overviewRowsCache
	pkgCountsCache     scenarioPkgCountsCache
	settingsCache      settingsPanelsCache
	filteredSetCache   filteredSettingsCache
	setCountsCache     scenarioSetCountsCache

	// Optional hooks for tests.
	refreshFunc     func(ctx context.Context) (*Snapshot, error)
	onRefreshDone   func()
	translateFunc   func(ctx context.Context, text string) (string, error)
	onTranslateDone func()
	launchFunc      func(desktopID string) error
	syncLocaleFunc  func(tag string)
}

//go:embed icon.svg
var embeddedAppIcon []byte

func newOverviewApp(snap *Snapshot, tr *I18n, repoRoot string, refreshedAt time.Time, live bool, persist bool) *OverviewApp {
	prefs := defaultPrefs()
	if persist {
		prefs = loadPrefs()
		for _, lang := range tr.Languages() {
			if lang.Code != "en" {
				tr.LoadAutoDescriptions(lang.Code, translationCachePath(lang.Code))
			}
		}
	}
	locale := tr.DefaultLocale()
	if prefs.Locale != "" && tr.HasLocale(prefs.Locale) {
		locale = prefs.Locale
	}
	appSVG, _ := ui.ParseSVG(embeddedAppIcon)
	a := &OverviewApp{
		snap:                      snap,
		tr:                        tr,
		repoRoot:                  repoRoot,
		appIconSVG:                appSVG,
		locale:                    locale,
		themeMode:                 prefs.Theme,
		sortMode:                  normalizeSortMode(prefs.Sort),
		keepNoticesOpen:           prefs.KeepNoticesOpen,
		disableSingleKeyShortcuts: prefs.DisableSingleKeyShortcuts,
		viewMode:                  viewOverview,
		refreshedAt:               refreshedAt,
		snapshotLive:              live,
		persistPrefs:              persist,
		overlayFocus:              newOverlayFocusManager(),
		island:                    newCaramelIsland(),
		viewCaramel:               newCaramelGroup(999),
		langCaramel:               newCaramelGroup(999),
		shelfCaramel:              newCaramelGroup(12),
	}
	if persist {
		a.syncLocaleFunc = mygo.App.SetLocale
	}
	a.icons = newIconCache(func() {
		if win := a.window(); win != nil {
			win.Update(func() {})
		}
	})
	return a
}

func (a *OverviewApp) setWindow(win *mygo.Window) {
	a.winMu.Lock()
	a.win = win
	a.winMu.Unlock()
}

func (a *OverviewApp) window() *mygo.Window {
	a.winMu.RLock()
	win := a.win
	a.winMu.RUnlock()
	return win
}

func (a *OverviewApp) prewarmIcons(snap *Snapshot) {
	if snap == nil || a.icons == nil {
		return
	}
	a.icons.Prewarm(snapshotIconPaths(snap))
}

func (a *OverviewApp) t(key string, vars map[string]any) string {
	return a.tr.T(a.locale, key, vars)
}

func (a *OverviewApp) ts(key string) string {
	return a.tr.TS(a.locale, key)
}

func (a *OverviewApp) describe(pkg Package) string {
	return a.tr.Describe(a.locale, pkg)
}

func (a *OverviewApp) saveUserPrefs() {
	if !a.persistPrefs {
		return
	}
	savePrefs(UserPrefs{
		Locale:                    a.locale,
		Theme:                     a.themeMode,
		Sort:                      a.sortMode,
		KeepNoticesOpen:           a.keepNoticesOpen,
		DisableSingleKeyShortcuts: a.disableSingleKeyShortcuts,
	})
}

func (a *OverviewApp) setLocale(code string) {
	if code == a.locale || !a.tr.HasLocale(code) {
		return
	}
	a.locale = code
	if code == "en" {
		a.translateDone = 0
		a.translateTotal = 0
		a.translateErr = ""
	}
	if a.syncLocaleFunc != nil {
		a.syncLocaleFunc(bcp47Locale(code))
	}
	a.saveUserPrefs()
	a.triggerTranslateMissing()
}

func (a *OverviewApp) cycleTheme() {
	switch a.themeMode {
	case ThemeAuto:
		a.themeMode = ThemeDark
	case ThemeDark:
		a.themeMode = ThemeLight
	default:
		a.themeMode = ThemeAuto
	}
	a.saveUserPrefs()
}

func (a *OverviewApp) themeLabel() string {
	switch a.themeMode {
	case ThemeLight:
		return a.t("toolbar.themeLight", nil)
	case ThemeDark:
		return a.t("toolbar.themeDark", nil)
	default:
		return a.t("toolbar.themeAuto", nil)
	}
}

func (a *OverviewApp) cycleSortMode() {
	switch a.sortMode {
	case SortDefault:
		a.sortMode = SortNameAsc
	case SortNameAsc:
		a.sortMode = SortNameDesc
	case SortNameDesc:
		a.sortMode = SortLocalFirst
	default:
		a.sortMode = SortDefault
	}
	a.resetMainScroll()
	a.saveUserPrefs()
}

func (a *OverviewApp) sortLabel() string {
	switch a.sortMode {
	case SortNameAsc:
		return a.t("toolbar.sortNameAsc", nil)
	case SortNameDesc:
		return a.t("toolbar.sortNameDesc", nil)
	case SortLocalFirst:
		return a.t("toolbar.sortLocalFirst", nil)
	default:
		if strings.TrimSpace(a.query) != "" {
			return a.t("toolbar.sortRelevance", nil)
		}
		return a.t("toolbar.sortDefault", nil)
	}
}

func (a *OverviewApp) setLocalOnly(v bool) {
	if a.localOnly == v {
		return
	}
	a.localOnly = v
	a.resetMainScroll()
}

func (a *OverviewApp) toggleLocalOnly() {
	a.setLocalOnly(!a.localOnly)
}

func (a *OverviewApp) setScopeFilter(scope string) {
	if scope == scopeAll {
		scope = ""
	}
	if a.scopeFilter == scope {
		return
	}
	a.scopeFilter = scope
	a.resetMainScroll()
}

func (a *OverviewApp) hasActiveScopeFilter() bool {
	return a.scopeFilter == scopeHome || a.scopeFilter == scopeSystem
}

func (a *OverviewApp) scopeFilterLabel(scope string) string {
	switch scope {
	case scopeHome:
		return a.t("toolbar.scopeHome", nil)
	case scopeSystem:
		return a.t("toolbar.scopeSystem", nil)
	default:
		return a.t("toolbar.scopeAll", nil)
	}
}

func (a *OverviewApp) detailScopeLabel(pkg Package) string {
	switch effectiveScope(pkg) {
	case scopeSystem:
		return a.t("detail.scopeSystem", nil)
	case scopeBoth:
		return a.t("detail.scopeBoth", nil)
	default:
		return a.t("detail.scopeHome", nil)
	}
}

func (a *OverviewApp) scopeSearchTerms(pkg Package) string {
	switch effectiveScope(pkg) {
	case scopeSystem:
		return "system nixos " + a.t("card.scopeSystem", nil) + " " + a.t("detail.scopeSystem", nil)
	case scopeBoth:
		return "home user system nixos home-manager both " + a.t("card.scopeBoth", nil) + " " + a.t("detail.scopeBoth", nil)
	default:
		return "home user home-manager " + a.t("toolbar.scopeHome", nil) + " " + a.t("detail.scopeHome", nil)
	}
}

func (a *OverviewApp) resetFilters() {
	a.query = ""
	a.lastQuery = ""
	a.localOnly = false
	a.scopeFilter = ""
	a.sectionID = ""
	a.resetMainScroll()
}

func (a *OverviewApp) syncQueryScroll() {
	if a.query != a.lastQuery {
		a.lastQuery = a.query
		a.resetMainScroll()
	}
}

func (a *OverviewApp) flashNotice(c *ui.Context, text string, dur time.Duration) {
	if c == nil {
		a.island.QueueFlash(text, dur, a.keepNoticesOpen)
		return
	}
	rm := c.Preferences().ReduceMotion
	if a.keepNoticesOpen {
		a.island.FlashPersistent(c, text, rm)
	} else {
		a.island.Flash(c, text, dur, rm)
	}
}

func (a *OverviewApp) copyAndFlash(c *ui.Context, text string) {
	c.WriteClipboard(text)
	preview := text
	if len([]rune(preview)) > 26 {
		preview = string([]rune(preview)[:25]) + "…"
	}
	a.flashNotice(c, a.t("island.copied", map[string]any{"text": preview}), 1800*time.Millisecond)
}

func (a *OverviewApp) openURLAndFlash(c *ui.Context, rawURL string) {
	trimmed := strings.TrimSpace(rawURL)
	if !isSafeHomepageURL(trimmed) {
		return
	}
	c.OpenURL(trimmed)
	a.flashNotice(c, a.t("island.opened", map[string]any{"text": trimHomepage(trimmed)}), 1800*time.Millisecond)
}

func (a *OverviewApp) packageSourceTarget(pkg Package) (displayPos, externalURL, localPath string, hasAction bool) {
	pos := strings.TrimSpace(strVal(pkg.Position))
	if pos == "" {
		return "", "", "", false
	}
	if pkg.Local {
		if absPath, ok := localSourcePath(a.repoRoot, pos); ok {
			return pos, "", absPath, true
		}
		if _, _, ok := parsePackagePosition(pos); ok {
			return pos, "", "", true
		}
		return pos, "", "", false
	}
	if a.snap != nil {
		if u := upstreamSourceURL(pos, a.snap.Meta.NixpkgsFullRev, a.snap.Meta.NixpkgsRev); u != "" {
			return pos, u, "", true
		}
	}
	return pos, "", "", false
}

func (a *OverviewApp) openPackageSource(c *ui.Context, pkg Package) {
	pos, externalURL, localPath, hasAction := a.packageSourceTarget(pkg)
	if !hasAction {
		return
	}
	if externalURL != "" {
		a.openURLAndFlash(c, externalURL)
		return
	}
	if localPath != "" {
		fileURI := (&url.URL{Scheme: "file", Path: localPath}).String()
		c.OpenURL(fileURI)
		a.island.Flash(c, a.t("island.opened", map[string]any{"text": pos}), 1800*time.Millisecond, c.Preferences().ReduceMotion)
		return
	}
	a.copyAndFlash(c, pos)
}

func (a *OverviewApp) openModulePath(c *ui.Context, rawModule string) {
	if absPath, displayPath, ok := localModulePath(a.repoRoot, rawModule); ok {
		fileURI := (&url.URL{Scheme: "file", Path: absPath}).String()
		c.OpenURL(fileURI)
		a.flashNotice(c, a.t("island.opened", map[string]any{"text": displayPath}), 1800*time.Millisecond)
		return
	}
	if relPath, _, ok := parsePackagePosition(rawModule); ok {
		a.copyAndFlash(c, relPath)
	}
}

// matchingSettingsPanel returns the best matching Settings panel for pkg by
// checking exact .nix module file tag equality first, then falling back to a
// panel in the package's scenario.
func (a *OverviewApp) matchingSettingsPanel(pkg Package) (settingPanel, bool, bool) {
	all, _ := a.cachedSettingsPanels()
	mod := strings.TrimSpace(strVal(pkg.Module))
	if mod != "" && strings.HasSuffix(mod, ".nix") {
		for _, pan := range all {
			if len(pan.nonEmptyRows) == 0 {
				continue
			}
			if pan.tag == mod {
				return pan, true, true
			}
		}
	}
	if pkg.Section != "" {
		var fallback settingPanel
		found := false
		for _, pan := range all {
			if len(pan.nonEmptyRows) == 0 || pan.Scenario != pkg.Section {
				continue
			}
			if pan.Key == pkg.Section {
				return pan, false, true
			}
			if !found {
				fallback = pan
				found = true
			}
		}
		if found {
			return fallback, false, true
		}
	}
	return settingPanel{}, false, false
}

func launchDesktopApp(desktopID string) error {
	cmd := exec.Command("gtk-launch", desktopID)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

func (a *OverviewApp) launchAppAndFlash(c *ui.Context, rawDesktopID, appName string) {
	id := strings.TrimSpace(rawDesktopID)
	if !isSafeDesktopID(id) {
		return
	}
	label := strings.TrimSpace(appName)
	if label == "" {
		label = id
	}
	fn := a.launchFunc
	if fn == nil {
		fn = launchDesktopApp
	}
	if err := fn(id); err != nil {
		a.island.Flash(c, a.t("island.launchFailed", map[string]any{"text": label}), 2400*time.Millisecond, c.Preferences().ReduceMotion)
		return
	}
	a.island.Flash(c, a.t("island.launched", map[string]any{"text": label}), 1800*time.Millisecond, c.Preferences().ReduceMotion)
}

func (a *OverviewApp) triggerRefresh(c *ui.Context, silent bool) {
	if a.refreshing {
		return
	}
	a.refreshing = true
	a.refreshErr = ""
	a.refreshErrDismissed = false
	if !silent && c != nil {
		a.island.Flash(c, a.t("toolbar.refreshing", nil), 30*time.Second, c.Preferences().ReduceMotion)
	} else if c != nil && a.island.noticePersistent {
		a.island.DismissNotice(c)
	}

	fn := a.refreshFunc
	if fn == nil {
		repo := a.repoRoot
		fn = func(ctx context.Context) (*Snapshot, error) {
			return evalFlakeSnapshot(ctx, repo)
		}
	}

	win := a.window()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		snap, err := fn(ctx)
		applyState := func() func() {
			a.refreshing = false
			if err != nil {
				a.refreshErr = err.Error()
				a.refreshErrDismissed = false
				if !silent {
					a.island.QueueFlash(a.t("island.refreshFailed", nil), 0, true)
				}
			} else {
				a.snap = snap
				a.refreshedAt = time.Now()
				a.snapshotLive = true
				a.refreshErr = ""
				a.refreshErrDismissed = false
				if !silent {
					a.island.QueueFlash(
						a.t("island.refreshDone", map[string]any{"count": snap.Meta.PackageCount}),
						2200*time.Millisecond,
						a.keepNoticesOpen,
					)
				} else if a.island.noticePersistent {
					a.island.DismissNotice(nil)
				}
				a.prewarmIcons(snap)
				a.triggerTranslateMissing()
			}
			return a.onRefreshDone
		}
		if win != nil {
			win.Update(func() {
				if onDone := applyState(); onDone != nil {
					onDone()
				}
			})
		} else {
			a.viewMu.Lock()
			onDone := applyState()
			a.viewMu.Unlock()
			if onDone != nil {
				onDone()
			}
		}
	}()
}

func (a *OverviewApp) triggerTranslateMissing() {
	locale := a.locale
	if locale == "en" || (!a.persistPrefs && a.translateFunc == nil) || a.translating || a.snap == nil {
		return
	}
	missing := a.tr.MissingAutoDescriptions(locale, a.snap.Sections)
	if len(missing) == 0 {
		a.translateDone = 0
		a.translateTotal = 0
		a.translateErr = ""
		return
	}
	a.translating = true
	a.translateDone = 0
	a.translateTotal = len(missing)
	a.translateErr = ""

	fn := a.translateFunc
	if fn == nil {
		fn = func(ctx context.Context, text string) (string, error) {
			return translateWithHyMT(ctx, defaultHyMTEndpoint, defaultHyMTModel, text)
		}
	}

	win := a.window()
	persist := a.persistPrefs
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		workers := min(defaultHyMTConcurrency, len(missing))
		jobs := make(chan Package)

		var (
			mu                sync.Mutex
			changed           bool
			sinceRepaint      int
			doneCount         int
			firstTransportErr string
			wg                sync.WaitGroup
		)

		for range workers {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for pkg := range jobs {
					if ctx.Err() != nil {
						return
					}
					src := strings.TrimSpace(strVal(pkg.Description))
					if src == "" {
						mu.Lock()
						doneCount++
						mu.Unlock()
						continue
					}
					zh, err := fn(ctx, src)
					if err != nil {
						if isTransportUnavailable(err) {
							mu.Lock()
							if firstTransportErr == "" {
								firstTransportErr = err.Error()
							}
							mu.Unlock()
							cancel()
							return
						}
						mu.Lock()
						doneCount++
						curDone := doneCount
						mu.Unlock()
						if win != nil {
							win.Update(func() {
								a.translateDone = curDone
							})
						}
						continue
					}
					a.tr.SetAutoDescription(locale, pkg.Pname, src, zh)
					mu.Lock()
					changed = true
					doneCount++
					curDone := doneCount
					sinceRepaint++
					repaint := win != nil && (sinceRepaint >= 4 || curDone == len(missing))
					if repaint {
						sinceRepaint = 0
					}
					mu.Unlock()
					if repaint {
						win.Update(func() {
							a.translateDone = curDone
						})
					}
				}
			}()
		}

	feed:
		for _, pkg := range missing {
			select {
			case <-ctx.Done():
				break feed
			case jobs <- pkg:
			}
		}
		close(jobs)
		wg.Wait()

		if changed && persist {
			_ = saveTranslationCache(translationCachePath(locale), a.tr.SnapshotAutoDescriptions(locale))
		}

		done := func() {
			a.translating = false
			a.translateDone = doneCount
			a.translateErr = firstTransportErr
			if a.onTranslateDone != nil {
				a.onTranslateDone()
			}
		}
		if win != nil {
			win.Update(done)
		} else {
			a.viewMu.Lock()
			a.translating = false
			a.translateDone = doneCount
			a.translateErr = firstTransportErr
			onDone := a.onTranslateDone
			a.viewMu.Unlock()
			if onDone != nil {
				onDone()
			}
		}
	}()
}

func containsAll(hay string, words []string) bool {
	for _, word := range words {
		if !strings.Contains(hay, word) {
			return false
		}
	}
	return true
}

func (a *OverviewApp) ensurePkgIndex() *pkgIndexCache {
	ver := a.tr.AutoDescVersion()
	if a.pkgIndex.snap == a.snap &&
		a.pkgIndex.locale == a.locale &&
		a.pkgIndex.autoDescVer == ver &&
		a.pkgIndex.sections != nil {
		return &a.pkgIndex
	}

	secs := make([][]pkgIndexEntry, len(a.snap.Sections))
	entryByKey := make(map[pkgKey]pkgIndexEntry, a.snap.Total)
	for i, sec := range a.snap.Sections {
		secLabel := a.t("sections."+sec.ID, nil)
		entries := make([]pkgIndexEntry, len(sec.Items))
		for j, pkg := range sec.Items {
			desc := a.describe(pkg)
			pkgSecLabel := secLabel
			if pkg.Section != sec.ID {
				pkgSecLabel = a.t("sections."+pkg.Section, nil)
			}
			fields := buildPkgSearchFields(pkg, desc, pkgSecLabel, a.scopeSearchTerms(pkg))
			hp := strVal(pkg.Homepage)
			trimmedHP := ""
			if hp != "" {
				trimmedHP = trimHomepage(hp)
			}
			entry := pkgIndexEntry{
				desc:            desc,
				fields:          fields,
				licenseText:     strings.Join(pkg.License, ", "),
				trimmedHomepage: trimmedHP,
			}
			entries[j] = entry
			entryByKey[pkgKey{section: pkg.Section, pname: pkg.Pname}] = entry
		}
		secs[i] = entries
	}
	a.pkgIndex = pkgIndexCache{
		snap:        a.snap,
		locale:      a.locale,
		autoDescVer: ver,
		sections:    secs,
		entryByKey:  entryByKey,
	}
	return &a.pkgIndex
}

func (a *OverviewApp) cachedPkgEntry(pkg Package) pkgIndexEntry {
	idx := a.ensurePkgIndex()
	if entry, ok := idx.entryByKey[pkgKey{section: pkg.Section, pname: pkg.Pname}]; ok {
		return entry
	}
	hp := strVal(pkg.Homepage)
	trimmedHP := ""
	if hp != "" {
		trimmedHP = trimHomepage(hp)
	}
	return pkgIndexEntry{
		desc:            a.describe(pkg),
		licenseText:     strings.Join(pkg.License, ", "),
		trimmedHomepage: trimmedHP,
	}
}

func sortPackages(items []Package, mode SortMode) {
	switch mode {
	case SortNameAsc:
		sort.SliceStable(items, func(i, j int) bool {
			li, lj := strings.ToLower(items[i].Pname), strings.ToLower(items[j].Pname)
			if li != lj {
				return li < lj
			}
			return items[i].Pname < items[j].Pname
		})
	case SortNameDesc:
		sort.SliceStable(items, func(i, j int) bool {
			li, lj := strings.ToLower(items[i].Pname), strings.ToLower(items[j].Pname)
			if li != lj {
				return li > lj
			}
			return items[i].Pname > items[j].Pname
		})
	case SortLocalFirst:
		sort.SliceStable(items, func(i, j int) bool {
			return items[i].Local && !items[j].Local
		})
	}
}

func (a *OverviewApp) pkgFilterCacheKey() pkgFilterCacheKey {
	return pkgFilterCacheKey{
		snap:        a.snap,
		locale:      a.locale,
		autoDescVer: a.tr.AutoDescVersion(),
		sectionID:   a.sectionID,
		query:       a.query,
		localOnly:   a.localOnly,
		scopeFilter: a.scopeFilter,
		sortMode:    a.sortMode,
	}
}

// matchesPkg evaluates package visibility using the shared structured query
// parser, scope filter, and local-only filter so counts and cards always agree.
func (a *OverviewApp) matchesPkg(pkg Package) bool {
	if a.localOnly && !pkg.Local {
		return false
	}
	if !matchesScopeFilter(pkg, a.scopeFilter) {
		return false
	}
	pq := parseSearchQuery(a.query)
	if pq.isEmpty() {
		return true
	}
	fields := buildPkgSearchFields(pkg, a.describe(pkg), a.t("sections."+pkg.Section, nil), a.scopeSearchTerms(pkg))
	_, ok := scorePkgSearch(fields, pq)
	return ok
}

func (a *OverviewApp) scenarioPkgCounts() (int, map[string]int) {
	ver := a.tr.AutoDescVersion()
	if a.pkgCountsCache.valid &&
		a.pkgCountsCache.snap == a.snap &&
		a.pkgCountsCache.locale == a.locale &&
		a.pkgCountsCache.autoDescVer == ver &&
		a.pkgCountsCache.query == a.query &&
		a.pkgCountsCache.localOnly == a.localOnly &&
		a.pkgCountsCache.scopeFilter == a.scopeFilter {
		return a.pkgCountsCache.total, a.pkgCountsCache.bySection
	}

	idx := a.ensurePkgIndex()
	pq := parseSearchQuery(a.query)
	bySection := make(map[string]int, len(a.snap.Sections))
	total := 0
	for i, sec := range a.snap.Sections {
		entries := idx.sections[i]
		n := 0
		for j, pkg := range sec.Items {
			if a.localOnly && !pkg.Local {
				continue
			}
			if !matchesScopeFilter(pkg, a.scopeFilter) {
				continue
			}
			if !pq.isEmpty() {
				if _, ok := scorePkgSearch(entries[j].fields, pq); !ok {
					continue
				}
			}
			n++
		}
		bySection[sec.ID] = n
		total += n
	}
	a.pkgCountsCache = scenarioPkgCountsCache{
		valid:       true,
		snap:        a.snap,
		locale:      a.locale,
		autoDescVer: ver,
		query:       a.query,
		localOnly:   a.localOnly,
		scopeFilter: a.scopeFilter,
		total:       total,
		bySection:   bySection,
	}
	return total, bySection
}

func (a *OverviewApp) scenarioSetCounts() (int, map[string]int) {
	if a.setCountsCache.valid &&
		a.setCountsCache.snap == a.snap &&
		a.setCountsCache.locale == a.locale &&
		a.setCountsCache.query == a.query {
		return a.setCountsCache.total, a.setCountsCache.bySection
	}

	all, _ := a.cachedSettingsPanels()
	words := strings.Fields(strings.ToLower(strings.TrimSpace(a.query)))
	bySection := make(map[string]int, len(a.snap.Sections))
	total := 0
	for _, pan := range all {
		if len(pan.nonEmptyRows) == 0 {
			continue
		}
		matched := len(words) == 0 || containsAll(pan.headHay, words)
		if !matched {
			for _, r := range pan.nonEmptyRows {
				if a.settingRowMatches(r, words) {
					matched = true
					break
				}
			}
		}
		if matched {
			bySection[pan.Scenario]++
			total++
		}
	}
	a.setCountsCache = scenarioSetCountsCache{
		valid:     true,
		snap:      a.snap,
		locale:    a.locale,
		query:     a.query,
		total:     total,
		bySection: bySection,
	}
	return total, bySection
}

func (a *OverviewApp) filteredSections() ([]Section, int) {
	key := a.pkgFilterCacheKey()
	if a.filteredSecCache.valid && a.filteredSecCache.key == key {
		return a.filteredSecCache.sections, a.filteredSecCache.shown
	}

	idx := a.ensurePkgIndex()
	pq := parseSearchQuery(a.query)
	useRelevance := a.sortMode == SortDefault && !pq.isEmpty()

	type scoredPkg struct {
		pkg   Package
		score float64
	}
	type scoredSec struct {
		sec      Section
		topScore float64
	}

	scoredSecs := make([]scoredSec, 0, len(a.snap.Sections))
	shown := 0
	for i, sec := range a.snap.Sections {
		if a.sectionID != "" && sec.ID != a.sectionID {
			continue
		}
		entries := idx.sections[i]
		scored := make([]scoredPkg, 0, len(sec.Items))
		for j, pkg := range sec.Items {
			if a.localOnly && !pkg.Local {
				continue
			}
			if !matchesScopeFilter(pkg, a.scopeFilter) {
				continue
			}
			if a.sectionID != "" && pkg.Section != a.sectionID {
				continue
			}
			var sc float64
			if !pq.isEmpty() {
				var ok bool
				sc, ok = scorePkgSearch(entries[j].fields, pq)
				if !ok {
					continue
				}
			}
			scored = append(scored, scoredPkg{pkg: pkg, score: sc})
		}
		if len(scored) > 0 {
			if useRelevance {
				sort.SliceStable(scored, func(a, b int) bool {
					return scored[a].score > scored[b].score
				})
			}
			items := make([]Package, len(scored))
			for k, sp := range scored {
				items[k] = sp.pkg
			}
			if !useRelevance {
				sortPackages(items, a.sortMode)
			}
			topScore := scored[0].score
			scoredSecs = append(scoredSecs, scoredSec{
				sec:      Section{ID: sec.ID, Label: sec.Label, Items: items},
				topScore: topScore,
			})
			shown += len(items)
		}
	}
	if useRelevance {
		sort.SliceStable(scoredSecs, func(i, j int) bool {
			return scoredSecs[i].topScore > scoredSecs[j].topScore
		})
	}
	out := make([]Section, len(scoredSecs))
	for i, ss := range scoredSecs {
		out[i] = ss.sec
	}

	a.filteredSecCache = filteredSectionsCache{
		valid:    true,
		key:      key,
		sections: out,
		shown:    shown,
	}
	return out, shown
}

func (a *OverviewApp) openOptionSheet(c *ui.Context, row settingRow, trigger *ui.Handle) {
	rCopy := row
	a.selectedOption = &rCopy
	if c != nil {
		a.optionSheetOpenAt = c.Now()
	}
	a.menuPkg = nil
	a.selectedPkg = nil
	a.overlayFocus.capture(trigger)
}

func (a *OverviewApp) closeOptionSheet(c *ui.Context) {
	if a.selectedOption == nil {
		return
	}
	a.selectedOption = nil
	a.overlayFocus.scheduleRestore(c)
}

func (a *OverviewApp) openDetailSheet(c *ui.Context, pkg Package, trigger *ui.Handle) {
	pCopy := pkg
	a.selectedPkg = &pCopy
	a.sheetOpenAt = c.Now()
	a.sheetProgramsExpanded = false
	a.sheetScroll.Y = 0
	a.menuPkg = nil
	a.overlayFocus.capture(trigger)
}

func (a *OverviewApp) closeDetailSheet(c *ui.Context) {
	if a.selectedPkg == nil {
		return
	}
	a.selectedPkg = nil
	a.sheetProgramsExpanded = false
	a.overlayFocus.scheduleRestore(c)
}

func (a *OverviewApp) openContextMenu(c *ui.Context, pkg Package, card ui.Element, trigger *ui.Handle, usePointer bool) {
	pCopy := pkg
	a.menuPkg = &pCopy
	a.menuOpenAt = c.Now()
	b := card.Bounds()
	if usePointer {
		if lx, ly, ok := card.PointerPosition(); ok {
			a.menuX = b.X + lx
			a.menuY = b.Y + ly
		} else {
			a.menuX = b.X + b.W*0.5
			a.menuY = b.Y + b.H*0.5
		}
	} else {
		a.menuX = b.X + b.W*0.5
		a.menuY = b.Y + b.H*0.5
	}
	a.overlayFocus.capture(trigger)
}

func (a *OverviewApp) closeContextMenu(c *ui.Context) {
	if a.menuPkg == nil {
		return
	}
	a.menuPkg = nil
	a.overlayFocus.scheduleRestore(c)
}

func (a *OverviewApp) expandedIslandHeight() float64 {
	h := islandExpandedBaseHeight
	if a.refreshErr != "" {
		h += 116
	} else if a.island.noticeText != "" {
		h += 38
	}
	if a.translating || a.translateErr != "" {
		h += 36
	}
	return math.Round(h * float64(a.typeScale().Scale))
}

func (a *OverviewApp) openIsland(c *ui.Context, winW float32) {
	a.overlayFocus.capture(&a.overlayFocus.islandHandle)
	a.island.ToggleWithSize(c, winW, a.expandedIslandHeight())
}

func (a *OverviewApp) closeIsland(c *ui.Context) {
	if !a.island.expanded {
		return
	}
	a.island.Collapse(c)
	a.overlayFocus.scheduleRestore(c)
}

func (a *OverviewApp) typeScale() TypeScale {
	return typeScaleFor(a.cachedTheme, a.cachedTextScale)
}

func (a *OverviewApp) view(c *ui.Context) {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()

	// Read desktop dark and accessibility preferences before setting the frame's Caramel theme.
	systemDark := c.Theme().Dark
	isDark := systemDark
	switch a.themeMode {
	case ThemeLight:
		isDark = false
	case ThemeDark:
		isDark = true
	}
	prefs := c.Preferences()
	textScale := normalizeTextScale(prefs.TextScale)
	if a.cachedTheme == nil ||
		a.cachedThemeDark != isDark ||
		a.cachedTextScale != textScale ||
		a.cachedHighContrast != prefs.HighContrast {
		a.cachedPal = paletteFor(isDark, prefs.HighContrast)
		a.cachedTheme = buildUITheme(a.cachedPal, prefs)
		a.cachedThemeDark = isDark
		a.cachedTextScale = textScale
		a.cachedHighContrast = prefs.HighContrast
	}
	pal := a.cachedPal
	c.SetTheme(a.cachedTheme)

	// Keep the OS window title synchronized with the active locale.
	title := a.t("app.title", map[string]any{"host": a.snap.Meta.Hostname})
	if a.win != nil && title != a.lastWinTitle {
		a.lastWinTitle = title
		a.win.SetTitle(title)
	}

	// Keyboard shortcuts.
	overlayOpen := a.menuPkg != nil || a.selectedPkg != nil || a.selectedOption != nil || a.island.expanded
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		a.searchHandle.Focus(c)
	}
	if !overlayOpen && (c.Shortcut(ui.Ctrl, ui.KeyK) || c.Shortcut(ui.Cmd, ui.KeyK) || (!a.disableSingleKeyShortcuts && !c.FocusTakesText() && c.Shortcut(0, ui.KeySlash))) {
		a.searchHandle.Focus(c)
	}
	if a.viewMode == viewOverview && !overlayOpen && !a.disableSingleKeyShortcuts && !c.FocusTakesText() {
		if c.Shortcut(0, ui.KeyJ) {
			sections, _ := a.filteredSections()
			a.overlayFocus.stepPackageFocus(c, sections, 1)
		} else if c.Shortcut(0, ui.KeyK) {
			sections, _ := a.filteredSections()
			a.overlayFocus.stepPackageFocus(c, sections, -1)
		}
	}
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		a.triggerRefresh(c, false)
	}
	if c.Shortcut(0, ui.KeyEscape) {
		switch {
		case a.menuPkg != nil:
			a.closeContextMenu(c)
		case a.selectedPkg != nil:
			a.closeDetailSheet(c)
		case a.selectedOption != nil:
			a.closeOptionSheet(c)
		case a.island.expanded:
			a.closeIsland(c)
		case a.query != "":
			a.query = ""
		}
	}

	a.syncQueryScroll()
	a.island.Step(c)

	winW, winH := c.Size()
	narrow := winW < 860+(textScale-1)*240

	// Root frame background and active language tag.
	c.Root().Background(pal.Bg).Lang(bcp47Locale(a.locale))

	if narrow {
		a.buildNarrowLayout(c, pal, winW)
	} else {
		a.buildWideLayout(c, pal, winW)
	}

	// Floating overlays: Caramel Island (top center), Detail Sheet (cp-pop),
	// Option Detail Sheet, and right-click Context Menu (cp-menu).
	a.buildIslandOverlay(c, pal, winW, winH)
	if a.selectedPkg != nil {
		a.buildDetailSheet(c, pal, winW)
	}
	if a.selectedOption != nil {
		a.buildOptionSheet(c, pal, winW)
	}
	if a.menuPkg != nil {
		a.buildContextMenu(c, pal, winW)
	}
	a.overlayFocus.flushRestore(c, a.menuPkg != nil || a.selectedPkg != nil || a.selectedOption != nil || a.island.expanded)
}

func (a *OverviewApp) buildWideLayout(c *ui.Context, pal Palette, winW float32) {
	ts := a.typeScale()
	sideW := min(ts.Px(254), winW*0.32)
	mainW := winW - sideW

	ui.Row(c).Fill().AlignItems(ui.Stretch).Children(func() {
		// Left warm sidebar rail.
		ui.Column(c).Width(sideW).Shrink(0).FillHeight().
			Background(pal.Rail).BorderWidth(0, 1, 0, 0).BorderColor(pal.Line).
			Children(func() {
				a.buildSidebarHeader(c, pal)
				ui.Scroll(c.Key("sidebar-scroll")).TrackScroll(&a.sideScroll).Grow(1).
					Padding(4, 12, 14, 12).Gap(10).Children(func() {
					a.buildViewSwitcher(c, pal)
					a.buildShelfNavVertical(c, pal)
				})
				a.buildSidebarFooter(c, pal)
			})

		// Main pane: top chrome with breathing room for floating Caramel Island,
		// toolbar, and scrollable content.
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).FillHeight().Children(func() {
			a.buildTopBar(c, pal, false, mainW)
			a.buildMainScroll(c, pal, mainW)
		})
	})
}

func (a *OverviewApp) buildNarrowLayout(c *ui.Context, pal Palette, winW float32) {
	ts := a.typeScale()
	ui.Column(c).Fill().Children(func() {
		a.buildTopBar(c, pal, true, winW)
		// Horizontal view + shelf navigation bar on narrow viewports.
		ui.Column(c).Padding(8, 16, 8, 16).Gap(8).
			Background(pal.Rail).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
			Children(func() {
				if winW < 380 {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						ui.Box(c).MinWidth(min(ts.Px(186), winW-32)).MaxWidthPercent(100).Shrink(1).Children(func() {
							a.buildViewSwitcher(c, pal)
						})
						a.buildLangSwitcher(c, pal)
					})
				} else {
					ui.Row(c).Gap(10).AlignItems(ui.Center).Justify(ui.SpaceBetween).Wrap().Children(func() {
						ui.Box(c).MinWidth(min(ts.Px(186), winW-32)).Shrink(0).Children(func() {
							a.buildViewSwitcher(c, pal)
						})
						ui.Box(c).MinWidth(min(ts.Px(156), winW-32)).Shrink(0).Children(func() {
							a.buildLangSwitcher(c, pal)
						})
					})
				}
				a.buildShelfNavHorizontal(c, pal)
			})
		a.buildMainScroll(c, pal, winW)
	})
}

func (a *OverviewApp) buildSidebarHeader(c *ui.Context, pal Palette) {
	ts := a.typeScale()
	ui.Row(c).Padding(18, 16, 12, 16).Gap(11).AlignItems(ui.Center).Children(func() {
		mark := ui.Box(c).Size(40, 40).Shrink(0).Radius(13).
			Background(pal.Card).Border(1, pal.Line).
			Shadow(0, 6, 14, -4, pal.Shadow).Center()
		mark.Children(func() {
			if a.appIconSVG != nil {
				ui.Image(c, a.appIconSVG).Size(32, 32).Fit(ui.Contain)
			} else {
				ui.Text(c, strings.ToUpper(a.snap.Meta.Hostname[:1])).Bold().FontSize(ts.BrandTitle()).TextColor(pal.Caramel)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, a.snap.Meta.Hostname).FontSize(ts.BrandTitle()).FontWeight(750).TextColor(pal.Ink).SingleLine()
			ui.Textf(c, "%s · %s", a.snap.Meta.System, a.snap.Meta.StateVersion).
				Font("monospace").FontSize(ts.Badge()).TextColor(pal.Mute).SingleLine()
		})
	})
}

func (a *OverviewApp) buildSidebarFooter(c *ui.Context, pal Palette) {
	ui.Column(c).Padding(10, 12, 14, 12).Gap(8).
		BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		a.buildLangSwitcher(c, pal)
		themeBtn := a.tinyChipButton(c, pal, a.themeLabel(), false)
		themeBtn.FillWidth()
		if themeBtn.Clicked() {
			a.cycleTheme()
		}
	})
}

type segmentedItem struct {
	key   string
	label string
}

type segmentedSwitcherConfig struct {
	caramel    *CaramelGroup
	rowKey     string
	rowLabel   string
	pad        float32
	gap        float32
	fill       ui.Color
	sheen      ui.Color
	activeInk  ui.Color
	minHeight  float32
	itemPadV   float32
	itemPadH   float32
	fontSize   float32
	fontWeight int
	items      []segmentedItem
	activeIdx  int
	onSelect   func(idx int)
}

func (a *OverviewApp) buildSegmentedSwitcher(c *ui.Context, pal Palette, cfg segmentedSwitcherConfig) {
	cfg.caramel.Sync(c, cfg.activeIdx)

	row := ui.Row(c.Key(cfg.rowKey)).Padding(cfg.pad).Gap(cfg.gap).Radius(999).
		Background(pal.Track).Role(ui.RoleTabList).FocusGroup(ui.Horizontal)
	if cfg.rowLabel != "" {
		row.Label(cfg.rowLabel)
	}
	cfg.caramel.RecordRow(row)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		cfg.caramel.Paint(p, r, cfg.fill, cfg.sheen, c.Preferences().ReduceMotion)
	})
	row.Children(func() {
		for idx, it := range cfg.items {
			mix := cfg.caramel.TextMix(c, idx)
			ink := pal.Mute.Mix(cfg.activeInk, mix)
			btn := applyFocusable(ui.Row(c.Key(it.key)), pal).Grow(1).
				MinHeight(cfg.minHeight).Padding(cfg.itemPadV, cfg.itemPadH).Radius(999).Center().
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(it.label).AccessSelected(idx == cfg.activeIdx)
			if btn.Pressed() && idx != cfg.activeIdx {
				btn.Opacity(0.72)
			}
			cfg.caramel.RecordItem(c, idx, btn)
			btn.Children(func() {
				ui.Text(c, it.label).FontSize(cfg.fontSize).FontWeight(cfg.fontWeight).TextColor(ink).SingleLine()
			})
			if btn.Clicked() {
				cfg.onSelect(idx)
			}
		}
	})
}

// buildViewSwitcher renders the Installed / Settings Caramel segmented control.
func (a *OverviewApp) buildViewSwitcher(c *ui.Context, pal Palette) {
	activeIdx := 0
	if a.viewMode == viewSettings {
		activeIdx = 1
	}
	modes := []activeView{viewOverview, viewSettings}
	ts := a.typeScale()
	a.buildSegmentedSwitcher(c, pal, segmentedSwitcherConfig{
		caramel:    a.viewCaramel,
		rowKey:     "view-seg",
		pad:        4,
		gap:        4,
		fill:       pal.Caramel,
		sheen:      ui.RGBA(255, 248, 232, 0.24),
		activeInk:  pal.CaramelInk,
		minHeight:  ts.Px(34),
		itemPadV:   ts.Px(6),
		itemPadH:   ts.Px(12),
		fontSize:   ts.Nav(),
		fontWeight: 700,
		items: []segmentedItem{
			{key: string(viewOverview), label: a.t("nav.installed", nil)},
			{key: string(viewSettings), label: a.t("nav.settings", nil)},
		},
		activeIdx: activeIdx,
		onSelect: func(idx int) {
			a.viewMode = modes[idx]
			a.resetMainScroll()
		},
	})
}

// buildLangSwitcher renders the language Caramel segmented control.
func (a *OverviewApp) buildLangSwitcher(c *ui.Context, pal Palette) {
	langs := a.tr.Languages()
	activeIdx := 0
	items := make([]segmentedItem, len(langs))
	for i, l := range langs {
		if l.Code == a.locale {
			activeIdx = i
		}
		items[i] = segmentedItem{key: "lang-" + l.Code, label: l.Name}
	}
	ts := a.typeScale()
	a.buildSegmentedSwitcher(c, pal, segmentedSwitcherConfig{
		caramel:    a.langCaramel,
		rowKey:     "lang-seg",
		rowLabel:   a.t("lang.label", nil),
		pad:        3,
		gap:        3,
		fill:       pal.Soft,
		sheen:      ui.RGBA(255, 250, 240, 0.14),
		activeInk:  pal.SoftInk,
		minHeight:  ts.Px(30),
		itemPadV:   ts.Px(5),
		itemPadH:   ts.Px(10),
		fontSize:   ts.Control(),
		fontWeight: 650,
		items:      items,
		activeIdx:  activeIdx,
		onSelect: func(idx int) {
			a.setLocale(langs[idx].Code)
		},
	})
}

type shelfItem struct {
	id    string
	label string
	count int
}

func (a *OverviewApp) buildShelfItems() ([]shelfItem, int) {
	var total int
	var counts map[string]int
	if a.viewMode == viewSettings {
		total, counts = a.scenarioSetCounts()
	} else {
		total, counts = a.scenarioPkgCounts()
	}

	shelves := make([]shelfItem, 0, len(a.snap.Sections)+1)
	shelves = append(shelves, shelfItem{
		id:    "",
		label: a.t("nav.allSections", nil),
		count: total,
	})
	for _, sec := range a.snap.Sections {
		shelves = append(shelves, shelfItem{
			id:    sec.ID,
			label: a.t("sections."+sec.ID, nil),
			count: counts[sec.ID],
		})
	}

	activeIdx := 0
	for i, s := range shelves {
		if s.id == a.sectionID {
			activeIdx = i
			break
		}
	}
	return shelves, activeIdx
}

func (a *OverviewApp) syncShelfCaramel(c *ui.Context, pal Palette, container ui.Element, activeIdx int) {
	a.shelfCaramel.Sync(c, activeIdx)
	a.shelfCaramel.RecordRow(container)
	sheen := ui.RGBA(255, 250, 240, 0.14)
	container.Draw(func(p *ui.Painter, r ui.Rect) {
		a.shelfCaramel.Paint(p, r, pal.Soft, sheen, c.Preferences().ReduceMotion)
	})
}

func (a *OverviewApp) bindShelfItem(c *ui.Context, el ui.Element, idx, activeIdx int, sectionID string, children func()) {
	if el.Pressed() && idx != activeIdx {
		el.Opacity(0.72)
	}
	a.shelfCaramel.RecordItem(c, idx, el)
	el.Children(children)
	if el.Clicked() {
		a.sectionID = sectionID
		a.resetMainScroll()
	}
}

// buildShelfNavVertical renders the vertical caramel scenario list in the sidebar.
func (a *OverviewApp) buildShelfNavVertical(c *ui.Context, pal Palette) {
	ts := a.typeScale()
	ui.Text(c, a.t("nav.scenarios", nil)).FontSize(ts.Micro()).FontWeight(700).
		LetterSpacing(0.8).TextColor(pal.Dim).Padding(6, 10, 0, 10)

	shelves, activeIdx := a.buildShelfItems()
	col := ui.Column(c.Key("shelf-nav-v")).Gap(3).Role(ui.RoleTabList).FocusGroup(ui.Vertical)
	a.syncShelfCaramel(c, pal, col, activeIdx)
	col.Children(func() {
		for idx, s := range shelves {
			mix := a.shelfCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.SoftInk, mix)
			countInk := pal.Dim.Mix(pal.SoftInk, mix)

			btn := applyFocusable(ui.Row(c.Key("shelf-"+s.id)), pal).MinHeight(ts.Px(34)).Padding(ts.Px(5), ts.Px(10)).Radius(12).
				AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(s.label).
				AccessSelected(idx == activeIdx)
			if btn.Hovered() && idx != activeIdx {
				btn.Background(pal.Track.Alpha(0.55))
			}
			if s.count == 0 && idx != activeIdx && !btn.Pressed() {
				btn.Opacity(0.48)
			}
			a.bindShelfItem(c, btn, idx, activeIdx, s.id, func() {
				w := 500
				if idx == activeIdx {
					w = 700
				}
				ui.Text(c, s.label).FontSize(ts.Nav()).FontWeight(w).TextColor(ink).Grow(1).SingleLine()
				ui.Textf(c, "%d", s.count).Font("monospace").FontSize(ts.Badge()).TextColor(countInk).SingleLine()
			})
		}
	})
}

// buildShelfNavHorizontal renders a wrapping Caramel pill strip for narrow
// viewports so every scenario stays visible with zero horizontal overflow.
func (a *OverviewApp) buildShelfNavHorizontal(c *ui.Context, pal Palette) {
	shelves, activeIdx := a.buildShelfItems()
	row := ui.Row(c.Key("shelf-nav-h")).Gap(6).Wrap().Role(ui.RoleTabList).FocusGroup(ui.Horizontal)
	a.syncShelfCaramel(c, pal, row, activeIdx)
	ts := a.typeScale()
	row.Children(func() {
		for idx, s := range shelves {
			mix := a.shelfCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.SoftInk, mix)
			border := pal.ControlBorder
			if idx == activeIdx {
				border = pal.FocusRing
			}
			chip := applyFocusable(ui.Row(c.Key("hchip-"+s.id)), pal).MinHeight(ts.Px(30)).Padding(ts.Px(4), ts.Px(11)).Radius(999).
				AlignItems(ui.Center).Gap(6).Border(1, border).
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(s.label).AccessSelected(idx == activeIdx)
			if chip.Hovered() && idx != activeIdx {
				chip.Border(1, pal.ControlBorderHover)
			}
			if s.count == 0 && idx != activeIdx && !chip.Pressed() {
				chip.Opacity(0.48)
			}
			a.bindShelfItem(c, chip, idx, activeIdx, s.id, func() {
				ui.Text(c, s.label).FontSize(ts.BodySmall()).FontWeight(650).TextColor(ink).SingleLine()
				ui.Textf(c, "%d", s.count).Font("monospace").FontSize(ts.Micro()).TextColor(ink.Alpha(0.78)).SingleLine()
			})
		}
	})
}

func (a *OverviewApp) buildTopBar(c *ui.Context, pal Palette, narrow bool, availW float32) {
	ts := a.typeScale()
	// Top spacer keeps controls completely clear of the floating Caramel Island.
	padX := float32(28)
	if narrow {
		padX = 16
	}
	topPad := 10 + float32(islandCompactHeight(float64(ts.Scale))) + 10
	compact := availW < ts.Px(460) || (a.viewMode == viewOverview && availW < ts.Px(840))

	renderSearch := func(fullWidth bool) {
		// Search box (never pudding-animated: inputs stay rock-solid).
		sf := ui.SearchField(c.Key("search"), &a.query).
			Placeholder(a.t("search.placeholder", nil)).
			Label(a.t("search.placeholder", nil)).
			Grow(1).Radius(14)
		if fullWidth {
			sf.MinWidth(0).FillWidth()
		} else {
			sf.MinWidth(min(ts.Px(140), 280)).MaxWidth(ts.Px(520))
		}
		sf.Bind(&a.searchHandle)
		if sf.Submitted() && a.viewMode == viewOverview {
			sections, _ := a.filteredSections()
			a.overlayFocus.focusFirstPackage(c, sections)
		}
		a.syncQueryScroll()
	}

	renderScopeFilter := func() {
		scopeOpts := []struct {
			id    string
			label string
		}{
			{"", a.t("toolbar.scopeAll", nil)},
			{scopeHome, a.t("toolbar.scopeHome", nil)},
			{scopeSystem, a.t("toolbar.scopeSystem", nil)},
		}
		ui.Row(c.Key("toolbar-scope-seg")).Padding(2).Gap(2).Radius(999).
			Background(pal.Track).Border(1, pal.ControlBorder).
			Role(ui.RoleTabList).Label(a.t("toolbar.scopeFilterLabel", nil)).FocusGroup(ui.Horizontal).
			Shrink(0).Children(func() {
			for _, opt := range scopeOpts {
				active := a.scopeFilter == opt.id
				bg := ui.RGBA(0, 0, 0, 0)
				ink := pal.Mute
				if active {
					bg = pal.Soft
					ink = pal.SoftInk
				}
				btn := applyFocusable(ui.Row(c.Key("scope-"+opt.id)), pal).
					MinHeight(ts.Px(28)).Padding(ts.Px(3), ts.Px(9)).Radius(999).Center().
					Background(bg).Cursor(ui.CursorPointer).
					Role(ui.RoleTab).Label(opt.label).AccessSelected(active)
				if btn.Hovered() && !active {
					ink = pal.Ink
				}
				applyTinyFade(btn)
				btn.Children(func() {
					ui.Text(c, opt.label).FontSize(ts.Control()).FontWeight(650).TextColor(ink).SingleLine()
				})
				if btn.Clicked() {
					a.setScopeFilter(opt.id)
				}
			}
		})
	}

	renderActions := func() {
		if a.viewMode == viewOverview {
			renderScopeFilter()

			localBtn := a.tinyChipButton(c.Key("toolbar-local"), pal, a.t("toolbar.localOnly", nil), a.localOnly).
				Checked(a.localOnly).AccessSelected(a.localOnly)
			if localBtn.Clicked() {
				a.toggleLocalOnly()
			}

			sortActive := a.sortMode != SortDefault || strings.TrimSpace(a.query) != ""
			sortBtn := a.tinyChipButton(c.Key("toolbar-sort"), pal, a.sortLabel(), sortActive)
			if sortBtn.Clicked() {
				a.cycleSortMode()
			}
		}

		// Refresh utility button (tiny tier: gentle opacity fade, no wobble).
		refLabel := a.t("toolbar.refresh", nil)
		if a.refreshing {
			refLabel = a.t("toolbar.refreshing", nil)
		}
		refBtn := a.tinyChipButton(c.Key("toolbar-refresh"), pal, refLabel, a.refreshing)
		if refBtn.Clicked() {
			a.triggerRefresh(c, false)
		}

		if narrow {
			themeBtn := a.tinyChipButton(c.Key("toolbar-theme"), pal, a.themeLabel(), false)
			if themeBtn.Clicked() {
				a.cycleTheme()
			}
		}
	}

	ui.Column(c).Padding(topPad, padX, 12, padX).Gap(8).
		Background(pal.Bg).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
		Children(func() {
			if compact {
				renderSearch(true)
				ui.Row(c.Key("toolbar-actions")).Gap(8).Wrap().AlignItems(ui.Center).Children(renderActions)
			} else {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					renderSearch(false)
					ui.Spacer(c)
					renderActions()
				})
			}
			a.buildActiveFilterChips(c, pal)
		})
}

func (a *OverviewApp) buildActiveFilterChips(c *ui.Context, pal Palette) {
	hasLocal := a.viewMode == viewOverview && a.localOnly
	hasScope := a.viewMode == viewOverview && a.hasActiveScopeFilter()
	hasSection := a.sectionID != ""
	hasQuery := a.query != ""
	activeCount := 0
	if hasLocal {
		activeCount++
	}
	if hasScope {
		activeCount++
	}
	if hasSection {
		activeCount++
	}
	if hasQuery {
		activeCount++
	}
	if activeCount == 0 {
		return
	}

	ui.Row(c.Key("active-filters")).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
		if hasScope {
			lbl := a.scopeFilterLabel(a.scopeFilter)
			chip := a.activeFilterChip(c.Key("filter-chip-scope"), pal, lbl+" ×",
				a.t("toolbar.removeFilter", map[string]any{"filter": lbl}))
			if chip.Clicked() {
				a.setScopeFilter("")
			}
		}
		if hasLocal {
			lbl := a.t("toolbar.localOnly", nil)
			chip := a.activeFilterChip(c.Key("filter-chip-local"), pal, lbl+" ×",
				a.t("toolbar.removeFilter", map[string]any{"filter": lbl}))
			if chip.Clicked() {
				a.setLocalOnly(false)
			}
		}
		if hasSection {
			lbl := a.t("sections."+a.sectionID, nil)
			chip := a.activeFilterChip(c.Key("filter-chip-section"), pal, lbl+" ×",
				a.t("toolbar.removeFilter", map[string]any{"filter": lbl}))
			if chip.Clicked() {
				a.sectionID = ""
				a.resetMainScroll()
			}
		}
		if hasQuery {
			preview := a.query
			if runes := []rune(preview); len(runes) > 18 {
				preview = string(runes[:17]) + "…"
			}
			chip := a.activeFilterChip(c.Key("filter-chip-query"), pal, fmt.Sprintf("“%s” ×", preview),
				a.t("toolbar.removeFilter", map[string]any{"filter": a.query}))
			if chip.Clicked() {
				a.query = ""
				a.lastQuery = ""
				a.resetMainScroll()
			}
		}
		if activeCount >= 2 {
			clearBtn := a.tinyChipButton(c.Key("filter-clear-all"), pal, a.t("toolbar.clearAll", nil), false)
			if clearBtn.Clicked() {
				a.resetFilters()
			}
		}
	})
}

func (a *OverviewApp) activeFilterChip(c *ui.Context, pal Palette, text, accessLabel string) ui.Element {
	ts := a.typeScale()
	btn := focusableButtonRow(c, pal, accessLabel).MinHeight(ts.Px(28)).Padding(ts.Px(4), ts.Px(10)).Radius(999).Center().
		Background(pal.Soft).Border(1, pal.Caramel.Alpha(0.45)).MaxWidthPercent(100).MinWidth(0).Shrink(1)
	if btn.Hovered() {
		btn.Border(1, pal.Caramel)
	}
	applyTinyFade(btn)
	btn.Children(func() {
		ui.Text(c, text).FontSize(ts.Caption()).FontWeight(650).TextColor(pal.SoftInk).SingleLine()
	})
	return btn
}

func (a *OverviewApp) tinyChipButton(c *ui.Context, pal Palette, label string, active bool) ui.Element {
	ts := a.typeScale()
	bg := pal.Card
	ink := pal.Mute
	border := pal.ControlBorder
	if active {
		bg = pal.Soft
		ink = pal.SoftInk
		border = pal.FocusRing
	}
	btn := focusableButtonRow(c, pal, label).MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(12)).Radius(999).Center().
		Background(bg).Border(1, border).Shrink(0)
	if btn.Hovered() && !active {
		btn.Border(1, pal.ControlBorderHover)
		ink = pal.Ink
	}
	applyTinyFade(btn)
	btn.Children(func() {
		ui.Text(c, label).FontSize(ts.Control()).FontWeight(650).TextColor(ink).SingleLine()
	})
	return btn
}

func (a *OverviewApp) resetMainScroll() {
	a.mainScroll.Y = 0
	a.overviewList.ScrollTo(0, ui.Start)
}

func overviewGridCols(contentW float32) int {
	cols := 3
	if contentW < 920 {
		cols = 2
	}
	if contentW < 580 {
		cols = 1
	}
	return cols
}

func (a *OverviewApp) overviewRows(cols int) []overviewRow {
	if cols < 1 {
		cols = 1
	}
	key := a.pkgFilterCacheKey()
	if a.overviewRowCache.valid && a.overviewRowCache.key == key && a.overviewRowCache.cols == cols {
		return a.overviewRowCache.rows
	}

	sections, shown := a.filteredSections()
	var rows []overviewRow
	if shown == 0 {
		rows = []overviewRow{
			{kind: overviewRowHeader, key: "header"},
			{kind: overviewRowTiles, key: "tiles"},
			{kind: overviewRowEmpty, key: "empty"},
		}
	} else {
		estRows := 3 + len(sections) + (shown+cols-1)/cols
		rows = make([]overviewRow, 0, estRows)
		rows = append(rows,
			overviewRow{kind: overviewRowHeader, key: "header"},
			overviewRow{kind: overviewRowTiles, key: "tiles"},
		)
		for secIdx, sec := range sections {
			rows = append(rows, overviewRow{
				kind:         overviewRowSectionHeader,
				key:          "sec-" + sec.ID,
				sectionID:    sec.ID,
				sectionIdx:   secIdx,
				sectionCount: len(sec.Items),
			})
			for start := 0; start < len(sec.Items); start += cols {
				end := min(start+cols, len(sec.Items))
				chunk := sec.Items[start:end]
				rows = append(rows, overviewRow{
					kind:      overviewRowPackageChunk,
					key:       "pkgrow-" + sec.ID + "-" + chunk[0].Pname,
					sectionID: sec.ID,
					pkgs:      chunk,
				})
			}
		}
		rows = append(rows, overviewRow{kind: overviewRowFooter, key: "footer"})
	}

	a.overviewRowCache = overviewRowsCache{
		valid: true,
		key:   key,
		cols:  cols,
		rows:  rows,
	}
	return rows
}

func (a *OverviewApp) buildMainScroll(c *ui.Context, pal Palette, availW float32) {
	padX := float32(28)
	if availW < 760 {
		padX = 16
	}
	contentW := availW - padX*2
	if contentW > 1140 {
		contentW = 1140
	}

	if a.viewMode == viewSettings {
		ui.Scroll(c.Key("main-scroll")).TrackScroll(&a.mainScroll).Grow(1).FillWidth().Children(func() {
			ui.Column(c).MaxWidth(1140+padX*2).Padding(22, padX, 56, padX).Gap(22).Children(func() {
				if a.refreshErr != "" && !a.refreshErrDismissed {
					a.buildRefreshErrorBanner(c, pal)
				}
				a.buildSettingsContent(c, pal, contentW)
			})
		})
		return
	}

	ts := a.typeScale()
	cols := overviewGridCols(contentW / ts.Scale)
	rows := a.overviewRows(cols)
	tileCols := 4
	if contentW < ts.Px(640) {
		tileCols = 2
	}
	if contentW < ts.Px(340) {
		tileCols = 1
	}

	a.overviewList.Key = func(i int) any {
		if i >= 0 && i < len(rows) {
			return rows[i].key
		}
		return i
	}

	if a.refreshErr != "" && !a.refreshErrDismissed {
		ui.Column(c).Grow(1).FillWidth().Children(func() {
			ui.Box(c).MaxWidth(1140+padX*2).Padding(22, padX, 0, padX).Children(func() {
				a.buildRefreshErrorBanner(c, pal)
			})
			ui.List(c.Key("overview-list"), &a.overviewList, len(rows), func(i int) {
				a.buildOverviewRow(c, pal, rows[i], cols, tileCols)
			}).Grow(1).FillWidth().Padding(16, padX, 56, padX).Gap(12)
		})
		return
	}

	ui.List(c.Key("overview-list"), &a.overviewList, len(rows), func(i int) {
		a.buildOverviewRow(c, pal, rows[i], cols, tileCols)
	}).Grow(1).FillWidth().Padding(22, padX, 56, padX).Gap(12)
}

func truncateErrorPreview(msg string, maxLines, maxRunes int) string {
	trimmed := strings.TrimSpace(msg)
	if trimmed == "" {
		return ""
	}
	rawLines := strings.Split(trimmed, "\n")
	lines := make([]string, 0, min(len(rawLines), maxLines))
	truncated := false
	for _, line := range rawLines {
		l := strings.TrimSpace(line)
		if l == "" {
			continue
		}
		if len(lines) >= maxLines {
			truncated = true
			break
		}
		lines = append(lines, l)
	}
	out := strings.Join(lines, "\n")
	runes := []rune(out)
	if len(runes) > maxRunes {
		out = string(runes[:maxRunes-1]) + "…"
		truncated = false
	}
	if truncated {
		out += "…"
	}
	return out
}

func (a *OverviewApp) buildRefreshErrorBanner(c *ui.Context, pal Palette) {
	ts := a.typeScale()
	preview := truncateErrorPreview(a.refreshErr, 3, 240)
	ui.Column(c.Key("refresh-error-banner")).Padding(14, 16).Gap(10).Radius(18).
		Background(pal.ErrorWash).Border(1, pal.ErrorLine).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(pal.Error).Shrink(0)
			ui.Text(c, a.t("error.refreshTitle", nil)).FontSize(ts.Body()).FontWeight(750).TextColor(pal.Error)
		})
		ui.Text(c, a.t("error.staleSnapshot", nil)).FontSize(ts.BodySmall()).TextColor(pal.Mute)
		ui.Box(c).Padding(ts.Px(10), ts.Px(12)).Radius(12).Background(pal.Card).Border(1, pal.ErrorLine).Children(func() {
			ui.Text(c, preview).Font("monospace").FontSize(ts.Caption()).LineHeight(1.45).TextColor(pal.Ink).Selectable()
		})
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			retryLabel := a.t("error.retry", nil)
			retryBtn := focusableButtonRow(c.Key("err-banner-retry"), pal, retryLabel).
				MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(14)).Radius(999).
				Background(pal.Caramel).Center()
			applyTinyFade(retryBtn)
			retryBtn.Children(func() {
				ui.Text(c, retryLabel).FontSize(ts.Control()).FontWeight(750).TextColor(pal.CaramelInk).SingleLine()
			})
			if retryBtn.Clicked() {
				a.triggerRefresh(c, false)
			}

			copyLabel := a.t("error.copy", nil)
			copyBtn := focusableButtonRow(c.Key("err-banner-copy"), pal, copyLabel).
				MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(12)).Radius(999).
				Background(pal.Card).Border(1, pal.ErrorLine).Center()
			if copyBtn.Hovered() {
				copyBtn.Border(1, pal.Error)
			}
			applyTinyFade(copyBtn)
			copyBtn.Children(func() {
				ui.Text(c, copyLabel).FontSize(ts.Control()).FontWeight(650).TextColor(pal.Ink).SingleLine()
			})
			if copyBtn.Clicked() {
				a.copyAndFlash(c, a.refreshErr)
			}

			dismissLabel := a.t("error.dismiss", nil)
			dismissBtn := focusableButtonRow(c.Key("err-banner-dismiss"), pal, dismissLabel).
				MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(12)).Radius(999).
				Background(pal.Track).Center()
			applyTinyFade(dismissBtn)
			dismissBtn.Children(func() {
				ui.Text(c, dismissLabel).FontSize(ts.Control()).FontWeight(650).TextColor(pal.Mute).SingleLine()
			})
			if dismissBtn.Clicked() {
				a.refreshErrDismissed = true
			}
		})
	})
}

func (a *OverviewApp) buildOverviewRow(c *ui.Context, pal Palette, row overviewRow, cols, tileCols int) {
	ts := a.typeScale()
	switch row.kind {
	case overviewRowHeader:
		// Editorial Header
		ui.Column(c).MaxWidth(1140).Gap(4).Children(func() {
			ui.Text(c, a.t("overview.title", nil)).FontSize(ts.PageTitle()).FontWeight(800).
				LetterSpacing(-0.4).TextColor(pal.Ink)
			ui.Text(c, a.t("overview.lead", map[string]any{
				"count": a.snap.Meta.PackageCount,
				"local": a.snap.Meta.LocalCount,
				"host":  a.snap.Meta.Hostname,
			})).FontSize(ts.Body()).TextColor(pal.Mute)
		})

	case overviewRowTiles:
		// 4 Pudding Metric Tiles (10px vertical padding + 12px list gap = 22px above & below)
		ui.Box(c).MaxWidth(1140).Padding(10, 0, 10, 0).Children(func() {
			ui.Grid(c).Columns(tileCols).Gap(12).Children(func() {
				a.metricTile(c, pal, "tile-pkgs", fmt.Sprint(a.snap.Meta.PackageCount), a.t("tile.packages", nil), "", false, false, func() {
					a.localOnly = false
					a.sectionID = ""
					a.resetMainScroll()
				})
				localCue := a.t("tile.filterCue", nil)
				if a.localOnly {
					localCue = a.t("tile.filterActiveCue", nil)
				}
				a.metricTile(c, pal, "tile-local", fmt.Sprint(a.snap.Meta.LocalCount), a.t("tile.local", nil), localCue, true, a.localOnly, func() {
					a.toggleLocalOnly()
				})
				copyCue := a.t("tile.copyCue", nil)
				a.metricTile(c, pal, "tile-nix", a.snap.Meta.NixpkgsRev, a.t("tile.nixpkgs", nil), copyCue, false, false, func() {
					a.copyAndFlash(c, a.snap.Meta.NixpkgsRev)
				})
				a.metricTile(c, pal, "tile-state", a.snap.Meta.StateVersion, a.t("tile.state", nil), copyCue, false, false, func() {
					a.copyAndFlash(c, a.snap.Meta.StateVersion)
				})
			})
		})

	case overviewRowEmpty:
		ui.Box(c).MaxWidth(1140).Children(func() {
			a.buildEmptyState(c, pal, a.overviewEmptyMessage())
		})

	case overviewRowSectionHeader:
		padTop := float32(0)
		if row.sectionIdx > 0 {
			padTop = 10
		}
		ui.Row(c).MaxWidth(1140).Padding(padTop, 0, 0, 0).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.t("sections."+row.sectionID, nil)).FontSize(ts.SectionTitle()).FontWeight(750).TextColor(pal.Ink)
			ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Track).Children(func() {
				ui.Textf(c, "%d", row.sectionCount).Font("monospace").FontSize(ts.Badge()).FontWeight(650).TextColor(pal.Mute)
			})
		})

	case overviewRowPackageChunk:
		ui.Grid(c).MaxWidth(1140).Columns(cols).Gap(12).Children(func() {
			for _, pkg := range row.pkgs {
				a.buildPackageCard(c, pal, pkg)
			}
		})

	case overviewRowFooter:
		ui.Box(c).MaxWidth(1140).Padding(10, 0, 0, 0).Children(func() {
			ui.Box(c).Padding(16, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
				ui.Text(c, a.t("foot.packages", map[string]any{
					"hm":     a.snap.Meta.HomeManagerRev,
					"system": a.snap.Meta.System,
				})).Font("monospace").FontSize(ts.Caption()).TextColor(pal.Dim)
			})
		})
	}
}

func (a *OverviewApp) overviewEmptyMessage() string {
	hasQuery := strings.TrimSpace(a.query) != ""
	switch {
	case hasQuery && a.localOnly:
		return a.t("empty.localSearch", nil)
	case !hasQuery && a.localOnly && a.sectionID != "":
		return a.t("empty.localInSection", map[string]any{
			"section": a.t("sections."+a.sectionID, nil),
		})
	case !hasQuery && a.localOnly:
		return a.t("empty.local", nil)
	case !hasQuery && a.sectionID != "":
		return a.t("empty.section", map[string]any{
			"section": a.t("sections."+a.sectionID, nil),
		})
	default:
		return a.t("empty.packages", nil)
	}
}

func (a *OverviewApp) settingsEmptyMessage() string {
	if strings.TrimSpace(a.query) == "" && a.sectionID != "" {
		return a.t("empty.settingsSection", map[string]any{
			"section": a.t("sections."+a.sectionID, nil),
		})
	}
	return a.t("empty.settings", nil)
}

func (a *OverviewApp) metricTile(c *ui.Context, pal Palette, key, value, label, cue string, accent, active bool, onClick func()) {
	ts := a.typeScale()
	bg := pal.Card
	if accent {
		bg = pal.Pudding
	}
	borderColor := pal.ControlBorder
	var borderW float32 = 1
	if active {
		borderColor = pal.FocusRing
		borderW = 2
	}
	tile := focusableButtonColumn(c.Key(key), pal, value+" "+label).Padding(15, 17).Gap(4).Radius(22).
		Background(bg).Border(borderW, borderColor).
		Shadow(0, 10, 22, -12, pal.Shadow).
		Shadow(0, 2, 6, -2, pal.ShadowTight)
	if active {
		tile.Checked(true).AccessSelected(true)
	}
	if tile.Hovered() && !active {
		tile.Border(1, pal.ControlBorderHover)
	}
	applyPudding(c, tile, 0.60)
	tile.Children(func() {
		ui.Text(c, value).FontSize(ts.MetricValue()).FontWeight(800).LetterSpacing(-0.4).TextColor(pal.Ink).SingleLine()
		ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
			ui.Text(c, label).FontSize(ts.Caption()).FontWeight(650).LetterSpacing(0.4).TextColor(pal.Mute).Grow(1).Shrink(1).SingleLine()
			if cue != "" {
				cueInk := pal.Dim
				if active {
					cueInk = pal.SoftInk
				}
				ui.Text(c, cue).FontSize(ts.Micro()).FontWeight(700).TextColor(cueInk).SingleLine().Shrink(0)
			}
		})
	})
	if tile.Clicked() && onClick != nil {
		onClick()
	}
}

func (a *OverviewApp) buildPackageCard(c *ui.Context, pal Palette, pkg Package) {
	ts := a.typeScale()
	borderColor := pal.Line
	if pkg.Local {
		borderColor = pal.LocalLine
	}

	cardHandle := a.overlayFocus.packageHandle(pkg.Pname)
	card := focusableButtonRow(c.Key("pkg-"+pkg.Pname), pal, pkg.Pname).Padding(14).Gap(12).Radius(22).
		Background(pal.Card).Border(1, borderColor).
		Shadow(0, 10, 22, -14, pal.Shadow).
		Shadow(0, 2, 5, -2, pal.ShadowTight).
		AlignItems(ui.Start)
	card.Bind(cardHandle)

	if card.Hovered() {
		card.Background(pal.CardHover).Border(1, pal.LineHover)
	}

	// Pudding jelly press & release on package cards!
	applyPudding(c, card, 0.72)

	card.Children(func() {
		// 44x44 Icon well
		iconBox := ui.Box(c).Size(44, 44).Shrink(0).Radius(14).
			Background(pal.Bg).Border(1, pal.Line).Center().Clip()
		iconBox.Children(func() {
			a.renderPackageIcon(c, pal, pkg, 32)
		})

		// Body
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
			// Name + Version + Local badge
			ui.Row(c).Gap(6).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, pkg.Pname).FontSize(ts.CardTitle()).FontWeight(700).TextColor(pal.Ink)
				if v := strVal(pkg.Version); v != "" {
					ui.Box(c).Padding(1, 7).Radius(7).Background(pal.Track).Children(func() {
						ui.Text(c, v).Font("monospace").FontSize(ts.Micro()).TextColor(pal.Mute).SingleLine()
					})
				}
				if pkg.Local {
					ui.Box(c).Padding(1, 7).Radius(7).Background(pal.LocalWash).Children(func() {
						ui.Text(c, a.t("card.thisRepo", nil)).FontSize(ts.Micro()).FontWeight(700).TextColor(pal.Local).SingleLine()
					})
				}
				switch effectiveScope(pkg) {
				case scopeSystem:
					ui.Box(c).Padding(1, 7).Radius(7).Background(pal.Soft).Children(func() {
						ui.Text(c, a.t("card.scopeSystem", nil)).FontSize(ts.Micro()).FontWeight(700).TextColor(pal.SoftInk).SingleLine()
					})
				case scopeBoth:
					ui.Box(c).Padding(1, 7).Radius(7).Background(pal.Soft).Children(func() {
						ui.Text(c, a.t("card.scopeBoth", nil)).FontSize(ts.Micro()).FontWeight(700).TextColor(pal.SoftInk).SingleLine()
					})
				}
			})

			entry := a.cachedPkgEntry(pkg)

			// Description (2 lines max)
			ui.Text(c, entry.desc).FontSize(ts.BodySmall()).LineHeight(1.42).TextColor(pal.Mute).MaxLines(2)

			// Footer: homepage + license
			hp := entry.trimmedHomepage
			lic := entry.licenseText
			if hp != "" || lic != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Wrap().Children(func() {
					if hp != "" {
						ui.Text(c, hp).Font("monospace").FontSize(ts.Micro()).
							TextColor(pal.SoftInk).SingleLine().Shrink(1)
					}
					if hp != "" && lic != "" {
						ui.Text(c, "·").FontSize(ts.Micro()).TextColor(pal.Dim)
					}
					if lic != "" {
						ui.Text(c, lic).Font("monospace").FontSize(ts.Micro()).
							TextColor(pal.Dim).SingleLine().Shrink(1)
					}
				})
			}
		})
	})

	if card.Clicked() {
		a.openDetailSheet(c, pkg, cardHandle)
	}
	if card.RightClicked() {
		a.openContextMenu(c, pkg, card, cardHandle, true)
	}
	if card.Shortcut(ui.Shift, ui.KeyF10) || card.Shortcut(0, ui.KeyContextMenu) {
		a.openContextMenu(c, pkg, card, cardHandle, false)
	}
}

func (a *OverviewApp) renderPackageIcon(c *ui.Context, pal Palette, pkg Package, size float32) {
	if p := strVal(pkg.Icon); p != "" {
		if img := a.icons.Get(p); img != nil {
			ui.Image(c, img).Size(size, size).Fit(ui.Contain)
			return
		}
	}
	ts := a.typeScale()
	ui.Text(c, monogramFor(pkg.Pname)).Font("monospace").FontSize(ts.Monogram(size)).FontWeight(750).TextColor(pal.Caramel)
}

func (a *OverviewApp) buildEmptyState(c *ui.Context, pal Palette, msg string) {
	ts := a.typeScale()
	ui.Column(c).Padding(36, 24).Gap(14).Radius(24).
		Background(pal.Card).Border(1, pal.Line).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msg).FontSize(ts.PanelTitle()).FontWeight(600).TextColor(pal.Mute)
		if a.query != "" || a.localOnly || a.hasActiveScopeFilter() || a.sectionID != "" {
			resetBtn := focusableButtonRow(c.Key("reset-filters"), pal, a.t("empty.reset", nil)).
				MinHeight(ts.Px(38)).Padding(ts.Px(8), ts.Px(18)).Radius(14).
				Background(pal.Caramel).Center()
			applyPudding(c, resetBtn, 0.55)
			resetBtn.Children(func() {
				ui.Text(c, a.t("empty.reset", nil)).FontSize(ts.Action()).FontWeight(700).TextColor(pal.CaramelInk)
			})
			if resetBtn.Clicked() {
				a.resetFilters()
			}
		}
	})
}

// buildSettingsPanels builds the scenario-grouped NixOS + Home Manager panels
// matching data.nix.
func (a *OverviewApp) buildSettingsPanels() []settingPanel {
	p := a.snap.Programs
	d := a.snap.Desktop
	core := a.snap.Core
	ai := a.snap.AI
	net := a.snap.Network
	gam := a.snap.Gaming
	med := a.snap.Media

	wmList := make([]string, 0, len(d.WindowManagers))
	for _, wm := range d.WindowManagers {
		if wm.Enable {
			wmList = append(wmList, fmt.Sprintf("%s (%s)", wm.Name, a.t("wm."+wm.Mode, nil)))
		}
	}

	ghosttyRows := []settingRow{{Key: "ghostty.enable", Value: p.Ghostty.Enable}}
	for _, k := range sortedMapKeys(p.Ghostty.Settings) {
		ghosttyRows = append(ghosttyRows, settingRow{Key: "ghostty." + k, Value: p.Ghostty.Settings[k]})
	}

	gitRows := []settingRow{{Key: "git.enable", Value: p.Git.Enable}}
	for _, pair := range flattenSettingMap(p.Git.Settings) {
		gitRows = append(gitRows, settingRow{Key: "git." + pair.Key, Value: pair.Value})
	}

	jjRows := []settingRow{{Key: "jujutsu.enable", Value: p.Jujutsu.Enable}}
	for _, k := range sortedMapKeys(p.Jujutsu.Settings) {
		if k == "user" || k == "signing" {
			continue
		}
		jjRows = append(jjRows, settingRow{Key: "jujutsu." + k, Value: p.Jujutsu.Settings[k]})
	}

	toolRows := make([]settingRow, 0, len(a.snap.Toolchain))
	for _, k := range sortedMapKeys(a.snap.Toolchain) {
		toolRows = append(toolRows, settingRow{Key: "toolchain." + k, Value: a.snap.Toolchain[k]})
	}

	return []settingPanel{
		{
			Scenario: "desktop",
			Key:      "desktop",
			Rows: []settingRow{
				{Key: "desktop.compositors", Value: wmList},
				{Key: "desktop.shell", Value: d.Shell},
				{Key: "desktop.greeter", Value: d.Greeter},
				{Key: "desktop.inputMethod", Value: d.InputMethod},
				{Key: "desktop.sessionVariables", Value: d.SessionVariables},
				{Key: "desktop.userServices", Value: d.UserServices},
				{Key: "desktop.userTimers", Value: d.UserTimers},
				{Key: "desktop.fonts", Value: d.Fonts},
			},
		},
		{
			Scenario: "shell",
			Key:      "fish",
			Rows: []settingRow{
				{Key: "fish.enable", Value: p.Fish.Enable},
				{Key: "fish.aliases", Value: p.Fish.Aliases},
				{Key: "fish.init", Value: codeValue{Code: p.Fish.InteractiveShellInit}},
			},
		},
		{Scenario: "shell", Key: "ghostty", Rows: ghosttyRows},
		{
			Scenario: "shell",
			Key:      "zoxide",
			Rows: []settingRow{
				{Key: "zoxide.enable", Value: p.Zoxide.Enable},
				{Key: "zoxide.options", Value: p.Zoxide.Options},
			},
		},
		{Scenario: "dev", Key: "git", Rows: gitRows},
		{Scenario: "dev", Key: "jujutsu", Rows: jjRows},
		{
			Scenario: "dev",
			Key:      "direnv",
			Rows: []settingRow{
				{Key: "direnv.enable", Value: p.Direnv.Enable},
				{Key: "direnv.nix-direnv", Value: p.Direnv.NixDirenv},
			},
		},
		{Scenario: "dev", Key: "toolchain", Rows: toolRows},
		{
			Scenario: "ai",
			Key:      "ai",
			Rows: []settingRow{
				{Key: "ai.docker", Value: ai.Docker},
				{Key: "ai.hyMt2", Value: ai.HyMt2},
			},
		},
		{
			Scenario: "gaming",
			Key:      "gaming",
			Rows: []settingRow{
				{Key: "gaming.steam", Value: gam.Steam},
				{Key: "gaming.gamescope", Value: gam.Gamescope},
				{Key: "gaming.gamemode", Value: gam.Gamemode},
				{Key: "gaming.ntsync", Value: gam.Ntsync},
				{Key: "gaming.dynamicBoost", Value: gam.DynamicBoost},
			},
		},
		{
			Scenario: "media",
			Key:      "media",
			Rows: []settingRow{
				{Key: "media.pipewire", Value: med.Pipewire},
				{Key: "media.rnnoise", Value: med.RNNoise},
				{Key: "media.mpv", Value: med.Mpv},
			},
		},
		{
			Scenario: "network",
			Key:      "network",
			Rows: []settingRow{
				{Key: "network.networkManager", Value: net.NetworkManager},
				{Key: "network.singBox", Value: net.SingBox},
				{Key: "network.openssh", Value: net.OpenSSH},
			},
		},
		{
			Scenario: "network",
			Key:      "ssh",
			Rows: []settingRow{
				{Key: "ssh.enable", Value: p.SSH.Enable},
				{Key: "ssh.hosts", Value: p.SSH.Hosts},
			},
		},
		{
			Scenario: "core",
			Key:      "core",
			Rows: []settingRow{
				{Key: "core.kernel", Value: core.Kernel},
				{Key: "core.bootloader", Value: a.formatBootloader(core.Bootloader)},
				{Key: "core.timezone", Value: core.Timezone},
				{Key: "core.locale", Value: core.Locale},
				{Key: "core.etcOverlay", Value: core.EtcOverlay},
				{Key: "core.zramSwap", Value: core.ZramSwap},
				{Key: "core.nixLd", Value: core.NixLd},
				{Key: "core.comma", Value: core.Comma},
				{Key: "core.nh", Value: core.Nh},
			},
		},
	}
}

func (a *OverviewApp) formatBootloader(raw string) string {
	token := raw
	if token == "systemd-boot (boot counting)" {
		token = "systemd-boot-boot-counting"
	}
	key := "bootloader." + token
	if translated := a.t(key, nil); translated != key {
		return translated
	}
	return raw
}

func flattenSettingMap(m map[string]any) []settingRow {
	var out []settingRow
	for _, group := range sortedMapKeys(m) {
		val := m[group]
		if nested, ok := val.(map[string]any); ok {
			for _, inner := range sortedMapKeys(nested) {
				out = append(out, settingRow{Key: group + "." + inner, Value: nested[inner]})
			}
		} else {
			out = append(out, settingRow{Key: group, Value: val})
		}
	}
	return out
}

func isEmptySettingValue(v any) bool {
	if v == nil {
		return true
	}
	switch x := v.(type) {
	case string:
		return x == ""
	case codeValue:
		return strings.TrimSpace(x.Code) == ""
	case []string:
		return len(x) == 0
	case []any:
		return len(x) == 0
	case map[string]string:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func (a *OverviewApp) resolveOptionMeta(key string) (OptionMeta, bool) {
	if a.snap == nil || len(a.snap.OptionMeta) == 0 {
		return OptionMeta{}, false
	}
	if m, ok := a.snap.OptionMeta[key]; ok && m.Path != "" {
		return m, true
	}
	// Compose freeform sub-key paths for settings maps (ghostty.*, git.*, jujutsu.*).
	for _, prefix := range []struct {
		rowPrefix string
		parentKey string
	}{
		{"ghostty.", "ghostty.settings"},
		{"git.", "git.settings"},
		{"jujutsu.", "jujutsu.settings"},
	} {
		if strings.HasPrefix(key, prefix.rowPrefix) && key != prefix.rowPrefix+"enable" {
			if parent, ok := a.snap.OptionMeta[prefix.parentKey]; ok && parent.Path != "" {
				sub := strings.TrimPrefix(key, prefix.rowPrefix)
				composed := parent
				composed.Path = parent.Path + "." + sub
				return composed, true
			}
		}
	}
	if strings.HasPrefix(key, "toolchain.") {
		if parent, ok := a.snap.OptionMeta["toolchain"]; ok && parent.Path != "" {
			return parent, true
		}
	}
	return OptionMeta{}, false
}

func formatNixValue(v any) string {
	switch x := v.(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	case string:
		b, _ := json.Marshal(x)
		return string(b)
	case codeValue:
		return "''\n" + strings.TrimSpace(x.Code) + "\n''"
	case []string:
		if len(x) == 0 {
			return "[ ]"
		}
		parts := make([]string, len(x))
		for i, s := range x {
			b, _ := json.Marshal(s)
			parts[i] = string(b)
		}
		return "[ " + strings.Join(parts, " ") + " ]"
	case map[string]string:
		if len(x) == 0 {
			return "{ }"
		}
		keys := sortedMapKeys(x)
		var b strings.Builder
		b.WriteString("{\n")
		for _, k := range keys {
			kb, _ := json.Marshal(k)
			vb, _ := json.Marshal(x[k])
			b.WriteString("  " + string(kb) + " = " + string(vb) + ";\n")
		}
		b.WriteString("}")
		return b.String()
	default:
		b, err := json.Marshal(x)
		if err != nil {
			return fmt.Sprint(x)
		}
		return string(b)
	}
}

func formatOptionSnippet(optionPath, scope string, val any) string {
	if optionPath == "" {
		return ""
	}
	header := "# configuration.nix\n"
	if scope == "home-manager" {
		header = "# home.nix\n"
	}
	return header + optionPath + " = " + formatNixValue(val) + ";"
}

func (a *OverviewApp) optionScopeLabel(scope string) string {
	if scope == "home-manager" {
		return a.t("settings.scopeHomeManager", nil)
	}
	return a.t("settings.scopeNixos", nil)
}

func (a *OverviewApp) prepareSettingRow(r settingRow, panelTag string) settingRow {
	r.empty = isEmptySettingValue(r.Value)
	r.label = a.ts(r.Key)
	r.panelTag = panelTag

	var raw string
	switch x := r.Value.(type) {
	case codeValue:
		raw = x.Code
		r.codeBody, r.codeLines = dedentCode(x.Code)
	case []string:
		raw = strings.Join(x, " ")
		r.tags = make([]settingTag, len(x))
		for i, s := range x {
			r.tags[i] = settingTag{raw: s, pretty: prettyPath(s)}
		}
	case []any:
		b, _ := json.Marshal(x)
		raw = string(b)
		r.tags = make([]settingTag, len(x))
		for i, item := range x {
			s := formatAnyCompact(item)
			r.tags[i] = settingTag{raw: s, pretty: prettyPath(s)}
		}
	case map[string]string:
		b, _ := json.Marshal(x)
		raw = string(b)
		keys := sortedMapKeys(x)
		r.tags = make([]settingTag, len(keys))
		for i, k := range keys {
			s := k + "=" + x[k]
			r.tags[i] = settingTag{raw: s, pretty: prettyPath(s)}
		}
	case map[string]any:
		b, _ := json.Marshal(x)
		raw = string(b)
		keys := sortedMapKeys(x)
		r.tags = make([]settingTag, len(keys))
		for i, k := range keys {
			s := k + "=" + formatAnyCompact(x[k])
			r.tags[i] = settingTag{raw: s, pretty: prettyPath(s)}
		}
	case string:
		raw = x
		r.scalarRaw = x
		r.scalarText = prettyPath(x)
	default:
		b, _ := json.Marshal(x)
		raw = string(b)
		r.scalarRaw = fmt.Sprint(x)
		r.scalarText = prettyPath(r.scalarRaw)
	}

	var metaExtra string
	if meta, ok := a.resolveOptionMeta(r.Key); ok {
		r.optionPath = meta.Path
		r.scope = meta.Scope
		r.optionType = meta.Type
		r.defaultVal = meta.Default
		r.description = meta.Description
		r.snippet = formatOptionSnippet(meta.Path, meta.Scope, r.Value)
		scopeTerms := meta.Scope
		if meta.Scope == "home-manager" {
			scopeTerms += " home manager"
		}
		metaExtra = " " + meta.Path + " " + scopeTerms + " " + meta.Type + " " + meta.Description
	}

	r.haystack = strings.ToLower(r.label + " " + r.Key + " " + raw + metaExtra)
	return r
}

func (a *OverviewApp) cachedSettingsPanels() ([]settingPanel, map[string]int) {
	if a.settingsCache.snap == a.snap &&
		a.settingsCache.locale == a.locale &&
		a.settingsCache.panels != nil {
		return a.settingsCache.panels, a.settingsCache.counts
	}

	panels := a.buildSettingsPanels()
	counts := make(map[string]int, len(a.snap.Sections))
	for i := range panels {
		pan := &panels[i]
		counts[pan.Scenario]++
		pan.title = a.ts(pan.Key)
		pan.tag = a.ts(pan.Key + ".tag")
		pan.scenarioLabel = a.t("sections."+pan.Scenario, nil)
		pan.headHay = strings.ToLower(pan.title + " " + pan.tag + " " + pan.Scenario + " " + pan.scenarioLabel)
		nonEmpty := make([]settingRow, 0, len(pan.Rows))
		for j := range pan.Rows {
			pan.Rows[j] = a.prepareSettingRow(pan.Rows[j], pan.tag)
			if !pan.Rows[j].empty {
				nonEmpty = append(nonEmpty, pan.Rows[j])
			}
		}
		pan.nonEmptyRows = nonEmpty
	}
	a.settingsCache = settingsPanelsCache{
		snap:   a.snap,
		locale: a.locale,
		panels: panels,
		counts: counts,
	}
	return panels, counts
}

func (a *OverviewApp) settingRowMatches(r settingRow, words []string) bool {
	if len(words) == 0 {
		return true
	}
	hay := r.haystack
	if hay == "" {
		hay = a.prepareSettingRow(r, r.panelTag).haystack
	}
	return containsAll(hay, words)
}

func (a *OverviewApp) filteredSettingsPanels() []settingPanel {
	if a.filteredSetCache.valid &&
		a.filteredSetCache.snap == a.snap &&
		a.filteredSetCache.locale == a.locale &&
		a.filteredSetCache.sectionID == a.sectionID &&
		a.filteredSetCache.query == a.query {
		return a.filteredSetCache.panels
	}

	all, _ := a.cachedSettingsPanels()
	words := strings.Fields(strings.ToLower(strings.TrimSpace(a.query)))
	var out []settingPanel
	for _, pan := range all {
		if a.sectionID != "" && pan.Scenario != a.sectionID {
			continue
		}
		if len(pan.nonEmptyRows) == 0 {
			continue
		}
		headHit := len(words) > 0 && containsAll(pan.headHay, words)
		var kept []settingRow
		if headHit || len(words) == 0 {
			kept = pan.nonEmptyRows
		} else {
			for _, r := range pan.nonEmptyRows {
				if a.settingRowMatches(r, words) {
					kept = append(kept, r)
				}
			}
		}
		if len(kept) > 0 {
			filtered := pan
			filtered.Rows = kept
			out = append(out, filtered)
		}
	}
	a.filteredSetCache = filteredSettingsCache{
		valid:     true,
		snap:      a.snap,
		locale:    a.locale,
		sectionID: a.sectionID,
		query:     a.query,
		panels:    out,
	}
	return out
}

func (a *OverviewApp) buildSettingsContent(c *ui.Context, pal Palette, contentW float32) {
	ts := a.typeScale()
	panels := a.filteredSettingsPanels()
	narrowRows := contentW < ts.Px(580)

	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, a.t("settings.title", nil)).FontSize(ts.PageTitle()).FontWeight(800).
			LetterSpacing(-0.4).TextColor(pal.Ink)
		ui.Text(c, a.t("settings.lead", nil)).FontSize(ts.Body()).TextColor(pal.Mute)
	})

	if len(panels) == 0 {
		a.buildEmptyState(c, pal, a.settingsEmptyMessage())
		return
	}

	type scenarioGroup struct {
		id     string
		panels []settingPanel
	}
	var groups []scenarioGroup
	for _, pan := range panels {
		if len(groups) == 0 || groups[len(groups)-1].id != pan.Scenario {
			groups = append(groups, scenarioGroup{id: pan.Scenario, panels: []settingPanel{pan}})
		} else {
			groups[len(groups)-1].panels = append(groups[len(groups)-1].panels, pan)
		}
	}

	for _, grp := range groups {
		grpID := grp.id
		grpModPath := "modules/" + grpID
		ui.Column(c.Key("set-grp-" + grpID)).Gap(12).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				ui.Text(c, a.t("sections."+grpID, nil)).FontSize(ts.SectionTitle()).FontWeight(750).TextColor(pal.Ink)
				grpTagBtn := focusableButtonBox(c.Key("set-grp-mod-"+grpID), pal, grpModPath).
					Padding(2, 9).Radius(999).Background(pal.Track).Border(1, pal.Line).
					MaxWidthPercent(100).MinWidth(0).Shrink(1)
				if grpTagBtn.Hovered() || grpTagBtn.Focused() {
					grpTagBtn.Background(pal.Soft).Border(1, pal.Caramel)
				}
				applyTinyFade(grpTagBtn)
				grpTagBtn.Children(func() {
					ui.Text(c, softWrapToken(grpModPath)+" ↗").Font("monospace").FontSize(ts.Badge()).FontWeight(650).TextColor(pal.SoftInk).MaxWidthPercent(100).MinWidth(0).Shrink(1)
				})
				if grpTagBtn.Clicked() {
					a.openModulePath(c, grpModPath)
				}
			})

			for _, pan := range grp.panels {
				title := pan.title
				if title == "" {
					title = a.ts(pan.Key)
				}
				tag := pan.tag
				if tag == "" {
					tag = a.ts(pan.Key + ".tag")
				}

				ui.Column(c.Key("panel-"+pan.Key)).Radius(22).
					Background(pal.Card).Border(1, pal.Line).
					Shadow(0, 10, 22, -14, pal.Shadow).Clip().
					Children(func() {
						// Panel Header
						ui.Row(c).Padding(13, 18).Gap(10).AlignItems(ui.Center).Wrap().
							BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
							ui.Row(c).Gap(10).AlignItems(ui.Center).Grow(1).MinWidth(0).Children(func() {
								ui.Box(c).Size(8, 8).Radius(4).Background(pal.Local).Shrink(0)
								ui.Text(c, title).FontSize(ts.PanelTitle()).FontWeight(750).TextColor(pal.Ink).MinWidth(0).Shrink(1)
							})
							tagBtn := focusableButtonBox(c.Key("panel-mod-"+pan.Key), pal, tag).
								Padding(2, 9).Radius(8).Background(pal.Track).Border(1, pal.Line).
								MaxWidthPercent(100).MinWidth(0).Shrink(1)
							if tagBtn.Hovered() || tagBtn.Focused() {
								tagBtn.Background(pal.Soft).Border(1, pal.Caramel)
							}
							applyTinyFade(tagBtn)
							tagBtn.Children(func() {
								ui.Text(c, softWrapToken(tag)+" ↗").Font("monospace").FontSize(ts.Badge()).FontWeight(600).TextColor(pal.SoftInk).MaxWidthPercent(100).MinWidth(0).Shrink(1)
							})
							if tagBtn.Clicked() {
								a.openModulePath(c, tag)
							}
						})

						// Panel Rows
						for i, r := range pan.Rows {
							row := r
							var bw float32 = 1
							if i == len(pan.Rows)-1 {
								bw = 0
							}
							rowLabel := row.label
							if rowLabel == "" {
								rowLabel = a.ts(row.Key)
							}
							renderMetaControls := func() {
								if row.optionPath == "" {
									return
								}
								ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).MinWidth(0).MaxWidthPercent(100).Children(func() {
									// Compact scope badge (NixOS or Home Manager)
									scopeBg := pal.Soft
									scopeInk := pal.SoftInk
									if row.scope == "home-manager" {
										scopeBg = pal.LocalWash
										scopeInk = pal.Local
									}
									ui.Box(c).Padding(1, 6).Radius(6).Background(scopeBg).Shrink(0).Children(func() {
										ui.Text(c, a.optionScopeLabel(row.scope)).FontSize(ts.Micro()).FontWeight(700).TextColor(scopeInk).SingleLine()
									})

									// Clickable monospace option path chip (copies canonical path)
									pathChip := focusableButtonBox(c.Key("opt-path-"+row.Key), pal, row.optionPath).
										Padding(1, 7).Radius(7).Background(pal.Track).Border(1, pal.Line).
										MaxWidthPercent(100).MinWidth(0).Shrink(1)
									if pathChip.Hovered() || pathChip.Focused() {
										pathChip.Border(1, pal.ControlBorderHover)
									}
									applyTinyFade(pathChip)
									pathChip.Children(func() {
										ui.Text(c, softWrapToken(row.optionPath)).Font("monospace").FontSize(ts.Micro()).
											TextColor(pal.Mute).MaxWidthPercent(100).MinWidth(0).Shrink(1)
									})
									if pathChip.Clicked() {
										a.copyAndFlash(c, row.optionPath)
									}

									// Inspect button opening the Option Detail Sheet
									optHandle := a.overlayFocus.optionHandle(row.Key)
									inspectLabel := a.t("settings.inspectOptionLabel", map[string]any{"path": row.optionPath})
									inspectBtn := focusableButtonBox(c.Key("opt-inspect-"+row.Key), pal, inspectLabel).
										Padding(1, 7).Radius(7).Background(pal.Card).Border(1, pal.ControlBorder).Shrink(0)
									inspectBtn.Bind(optHandle)
									if inspectBtn.Hovered() || inspectBtn.Focused() {
										inspectBtn.Background(pal.Soft).Border(1, pal.Caramel)
									}
									applyTinyFade(inspectBtn)
									inspectBtn.Children(func() {
										ui.Text(c, a.t("settings.inspectOption", nil)).FontSize(ts.Micro()).FontWeight(650).TextColor(pal.SoftInk).SingleLine()
									})
									if inspectBtn.Clicked() {
										a.openOptionSheet(c, row, optHandle)
									}
								})
							}
							if narrowRows {
								ui.Column(c.Key(row.Key)).Padding(10, 18).Gap(6).
									BorderWidth(0, 0, bw, 0).BorderColor(pal.Line).Children(func() {
									ui.Text(c, rowLabel).Font("monospace").FontSize(ts.Control()).TextColor(pal.Mute)
									renderMetaControls()
									a.renderSettingValue(c, pal, row)
								})
							} else {
								ui.Row(c.Key(row.Key)).Padding(10, 18).Gap(16).AlignItems(ui.Start).
									BorderWidth(0, 0, bw, 0).BorderColor(pal.Line).Children(func() {
									ui.Column(c).Width(ts.Px(210)).Shrink(0).Gap(4).MinWidth(0).Children(func() {
										ui.Text(c, rowLabel).Font("monospace").FontSize(ts.BodySmall()).TextColor(pal.Mute)
									})
									ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(6).Children(func() {
										a.renderSettingValue(c, pal, row)
										renderMetaControls()
									})
								})
							}
						}
					})
			}
		})
	}

	ui.Box(c).Padding(16, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, a.t("foot.settings", nil)).Font("monospace").FontSize(ts.Caption()).TextColor(pal.Dim)
	})
}

func (a *OverviewApp) renderSettingValue(c *ui.Context, pal Palette, r settingRow) {
	ts := a.typeScale()
	switch x := r.Value.(type) {
	case codeValue:
		body, lineCount := r.codeBody, r.codeLines
		// Collapsible script block: intentionally NOT pudding-animated (Pitfall #9).
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Wrap().Children(func() {
				marker := "▸ "
				if a.fishCodeOpen {
					marker = "▾ "
				}
				toggle := focusableButtonRow(c.Key("toggle-"+r.Key), pal, a.t("card.lines", map[string]any{"n": lineCount})).
					Padding(4, 10).Radius(10).Background(pal.Soft)
				applyTinyFade(toggle)
				toggle.Children(func() {
					ui.Text(c, marker+a.t("card.lines", map[string]any{"n": lineCount})).
						FontSize(ts.Control()).FontWeight(650).TextColor(pal.SoftInk)
				})
				if toggle.Clicked() {
					a.fishCodeOpen = !a.fishCodeOpen
				}
				if a.fishCodeOpen {
					copyBtn := a.tinyChipButton(c, pal, a.t("card.copyCode", nil), false)
					if copyBtn.Clicked() {
						a.copyAndFlash(c, body)
					}
				}
			})
			if a.fishCodeOpen {
				ui.Box(c).Padding(12, 14).Radius(14).Background(pal.Bg).Border(1, pal.Line).
					Selectable().Children(func() {
					ui.Text(c, body).Font("monospace").FontSize(ts.Caption()).LineHeight(1.48).TextColor(pal.Ink)
				})
			}
		})

	case bool:
		color := pal.Dim
		label := a.t("value.off", nil)
		if x {
			color = pal.Local
			label = a.t("value.on", nil)
		}
		ui.Text(c, label).FontSize(ts.Nav()).FontWeight(700).TextColor(color)

	case []string, []any, map[string]string, map[string]any:
		a.renderInlineTags(c, pal, r.tags)

	default:
		a.renderSettingChip(c, pal, "val-"+r.Key, r.scalarText, r.scalarRaw, false)
	}
}

func formatAnyCompact(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			parts = append(parts, fmt.Sprint(item))
		}
		return strings.Join(parts, " ")
	case map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	default:
		return fmt.Sprint(x)
	}
}

func (a *OverviewApp) renderSettingChip(c *ui.Context, pal Palette, key, displayText, rawValue string, pill bool) {
	ts := a.typeScale()
	chip := focusableButtonBox(c.Key(key), pal, displayText).
		MaxWidthPercent(100).MinWidth(0).Shrink(1)
	fontSize := ts.BodySmall()
	if pill {
		fontSize = ts.Caption()
		chip.Padding(3, 9).Radius(9).Background(pal.Bg).Border(1, pal.ControlBorder)
		if chip.Hovered() {
			chip.Border(1, pal.ControlBorderHover)
		}
	} else {
		chip.Radius(6)
	}
	applyTinyFade(chip)
	chip.Children(func() {
		ui.Text(c, softWrapToken(displayText)).Font("monospace").FontSize(fontSize).
			TextColor(pal.Ink).MaxWidthPercent(100).MinWidth(0).Shrink(1)
	})
	if chip.Clicked() {
		a.copyAndFlash(c, rawValue)
	}
}

func (a *OverviewApp) renderInlineTags(c *ui.Context, pal Palette, items []settingTag) {
	ui.Row(c).Gap(6).Wrap().MinWidth(0).MaxWidthPercent(100).Children(func() {
		for idx, item := range items {
			a.renderSettingChip(c, pal, fmt.Sprintf("tag-%d", idx), item.pretty, item.raw, true)
		}
	})
}

// buildIslandOverlay renders the floating top-center CaramelIsland driven by
// three analytical damped springs (real W/H/R — never scaled!).
func (a *OverviewApp) buildIslandOverlay(c *ui.Context, pal Palette, winW, winH float32) {
	ts := a.typeScale()
	desiredH := a.expandedIslandHeight()
	scaleChanged := a.island.SyncScale(c, ts.Scale, winW, winH, desiredH)

	// Keep idle bean width neatly sized to current filter/host/status text.
	var pillText string
	var pillRight string
	switch {
	case a.island.noticeText != "":
		pillText = a.island.noticeText
	case a.translating:
		pillText = a.t("island.translating", map[string]any{
			"done":  a.translateDone,
			"total": a.translateTotal,
		})
	case a.translateErr != "":
		pillText = a.t("island.translateFailed", nil)
	case a.viewMode == viewSettings:
		allPanels, _ := a.cachedSettingsPanels()
		totalPanels := len(allPanels)
		pillText = a.snap.Meta.Hostname
		if a.query != "" || a.sectionID != "" {
			shownPanels := len(a.filteredSettingsPanels())
			pillRight = a.t("island.filtered", map[string]any{
				"shown": shownPanels,
				"count": totalPanels,
			})
		} else {
			pillRight = a.t("island.panels", map[string]any{
				"count": totalPanels,
			})
		}
	case a.viewMode == viewOverview && (a.query != "" || a.localOnly || a.hasActiveScopeFilter() || a.sectionID != ""):
		_, shown := a.filteredSections()
		pillText = a.snap.Meta.Hostname
		pillRight = a.t("island.filtered", map[string]any{
			"shown": shown,
			"count": a.snap.Meta.PackageCount,
		})
	default:
		pillText = a.snap.Meta.Hostname
		pillRight = a.t("island.pkgs", map[string]any{
			"count": a.snap.Meta.PackageCount,
		})
	}

	if !a.island.expanded {
		scale := float64(ts.Scale)
		wantH := islandCompactHeight(scale)
		wantR := islandCompactRadius(scale)
		var wantW float64
		if a.island.noticeText != "" {
			wantW = islandNoticeWidth(pillText, scale, winW)
		} else {
			wantW = islandIdleWidth(pillText, pillRight, scale, winW)
		}
		if scaleChanged || (a.island.phase == islandStill && (wantW < a.island.final.W-6 || wantW > a.island.final.W+6 || wantH != a.island.final.H)) {
			shape := islandShape{W: wantW, H: wantH, R: wantR}
			if a.island.noticeText == "" {
				a.island.bean = shape
			}
			a.island.To(shape, false, c.Preferences().ReduceMotion || scaleChanged, c.Now())
		}
	}

	if a.island.expanded {
		a.island.ResizeExpanded(c, winW, winH, a.expandedIslandHeight())
	}

	w := a.island.Width()
	h := a.island.Height()
	rad := a.island.Radius()
	left := (winW - w) * 0.5
	if left < 10 {
		left = 10
	}

	dotColor := pal.IslandGold
	switch {
	case a.refreshing || a.translating:
		dotColor = pal.Local
	case a.refreshErr != "" || a.translateErr != "":
		dotColor = pal.IslandError
	}

	baseLabel := a.t("island.label", map[string]any{"host": a.snap.Meta.Hostname})
	pillLabel := baseLabel
	switch {
	case a.island.noticeText != "":
		pillLabel = baseLabel + " — " + a.island.noticeText
	case a.refreshErr != "":
		pillLabel = baseLabel + " — " + a.t("island.refreshFailed", nil)
	case a.translating:
		pillLabel = baseLabel + " — " + a.t("island.translating", map[string]any{
			"done":  a.translateDone,
			"total": a.translateTotal,
		})
	case a.translateErr != "":
		pillLabel = baseLabel + " — " + a.t("island.translateFailed", nil)
	}

	ui.Overlay(c, func() {
		isl := ui.Box(c.Key("caramel-island")).Absolute().Top(10).Left(left).
			Size(w, h).Radius(rad).Background(pal.IslandBg).
			Shadow(0, 12, 28, -10, ui.RGBA(0, 0, 0, 0.55)).
			Clip()

		alpha := a.island.ContentAlpha()

		if !a.island.expanded {
			applyFocusable(isl, pal).Cursor(ui.CursorPointer).
				Role(ui.RoleButton).Label(pillLabel).
				Bind(&a.overlayFocus.islandHandle)
			a.island.SetNoticePaused(c, isl.Hovered() || isl.Focused())
			isl.Children(func() {
				ui.Row(c).Fill().Padding(0, 15).Gap(8).AlignItems(ui.Center).Opacity(alpha).Children(func() {
					ui.Box(c).Size(8, 8).Radius(4).Background(dotColor).Shrink(0)
					ui.Text(c, pillText).FontSize(ts.BodySmall()).FontWeight(700).TextColor(pal.IslandInk).SingleLine()
					if pillRight != "" {
						ui.Spacer(c)
						ui.Text(c, pillRight).Font("monospace").FontSize(ts.Control()).FontWeight(700).
							TextColor(pal.IslandGold).SingleLine()
					}
				})
			})
			if isl.Clicked() {
				a.openIsland(c, winW)
			}
			return
		}

		isl.Role(ui.RoleDialog).Label(baseLabel).Modal()

		// Expanded System Snapshot Card inside the Caramel Island.
		localRatio := float32(0)
		if a.snap.Meta.PackageCount > 0 {
			localRatio = float32(a.snap.Meta.LocalCount) / float32(a.snap.Meta.PackageCount)
		}
		snapSub := a.t("island.snapshotEmbedded", nil)
		if a.snapshotLive && !a.refreshedAt.IsZero() {
			snapSub = a.t("island.snapshotLive", map[string]any{"time": a.refreshedAt.Format("15:04:05")})
		}

		needsScroll := winH > 0 && desiredH > float64(winH-32)
		renderExpandedBody := func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(10, 10).Radius(5).Background(dotColor).Shrink(0)
				ui.Textf(c, "%s · %s", a.snap.Meta.Hostname, a.snap.Meta.StateVersion).
					FontSize(ts.PanelTitle()).FontWeight(800).TextColor(pal.IslandInk).SingleLine()
				ui.Spacer(c)
				ui.Textf(c, "nix %s", a.snap.Meta.NixpkgsRev).
					Font("monospace").FontSize(ts.Badge()).TextColor(pal.IslandGold).SingleLine()
			})
			ui.Text(c, a.t("island.localRatio", map[string]any{
				"local": a.snap.Meta.LocalCount,
				"count": a.snap.Meta.PackageCount,
			})+" · "+snapSub).FontSize(ts.Control()).TextColor(pal.IslandMute)

			// Caramel progress bar showing local derivations share
			ui.Box(c).Height(6).FillWidth().Radius(9).Background(pal.IslandBar).Clip().Children(func() {
				ui.Box(c).Height(6).WidthPercent(localRatio * 100).Radius(9).Background(pal.IslandGold)
			})

			if a.refreshErr != "" {
				errPreview := truncateErrorPreview(a.refreshErr, 2, 160)
				ui.Column(c.Key("isl-error-card")).Padding(ts.Px(8), ts.Px(10)).Gap(6).Radius(12).
					Background(pal.IslandBar).Border(1, pal.IslandError.Alpha(0.45)).Children(func() {
					ui.Text(c, a.t("island.refreshErrorTitle", nil)).
						FontSize(ts.Caption()).FontWeight(750).TextColor(pal.IslandError).SingleLine()
					ui.Text(c, errPreview).Font("monospace").FontSize(ts.Badge()).LineHeight(1.35).
						TextColor(pal.IslandInk).Selectable()
					ui.Row(c).Gap(6).Wrap().AlignItems(ui.Center).Children(func() {
						copyErrLabel := a.t("island.copyError", nil)
						copyBtn := focusableButtonRow(c.Key("isl-copy-err"), pal, copyErrLabel).
							MinHeight(ts.Px(24)).Padding(ts.Px(3), ts.Px(10)).Radius(999).
							Background(pal.IslandBg).Border(1, pal.IslandError.Alpha(0.35)).Center()
						applyTinyFade(copyBtn)
						copyBtn.Children(func() {
							ui.Text(c, copyErrLabel).FontSize(ts.Badge()).FontWeight(650).TextColor(pal.IslandInk).SingleLine()
						})
						if copyBtn.Clicked() {
							a.copyAndFlash(c, a.refreshErr)
						}

						dismissLabel := a.t("island.dismiss", nil)
						dismissBtn := focusableButtonRow(c.Key("isl-dismiss-err"), pal, dismissLabel).
							MinHeight(ts.Px(24)).Padding(ts.Px(3), ts.Px(10)).Radius(999).
							Background(pal.IslandBg).Center()
						applyTinyFade(dismissBtn)
						dismissBtn.Children(func() {
							ui.Text(c, dismissLabel).FontSize(ts.Badge()).FontWeight(650).TextColor(pal.IslandMute).SingleLine()
						})
						if dismissBtn.Clicked() {
							a.refreshErr = ""
							a.refreshErrDismissed = false
							a.island.DismissNotice(c)
						}
					})
				})
			} else if a.island.noticeText != "" {
				ui.Row(c.Key("isl-notice-row")).Padding(ts.Px(5), ts.Px(10)).Gap(8).Radius(10).
					Background(pal.IslandBar).AlignItems(ui.Center).Children(func() {
					ui.Text(c, a.island.noticeText).FontSize(ts.Caption()).TextColor(pal.IslandInk).Grow(1).SingleLine()
					dismissLabel := a.t("island.dismiss", nil)
					dismissBtn := focusableButtonRow(c.Key("isl-dismiss-notice"), pal, dismissLabel).
						MinHeight(ts.Px(22)).Padding(ts.Px(2), ts.Px(8)).Radius(999).Background(pal.IslandBg).Center()
					applyTinyFade(dismissBtn)
					dismissBtn.Children(func() {
						ui.Text(c, dismissLabel).FontSize(ts.Micro()).FontWeight(650).TextColor(pal.IslandMute).SingleLine()
					})
					if dismissBtn.Clicked() {
						a.island.DismissNotice(c)
					}
				})
			}

			if a.translating {
				ui.Row(c.Key("isl-translate-status")).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(pal.Local).Shrink(0)
					ui.Text(c, a.t("island.translating", map[string]any{
						"done":  a.translateDone,
						"total": a.translateTotal,
					})).FontSize(ts.Caption()).FontWeight(650).TextColor(pal.IslandGold).SingleLine()
				})
			} else if a.translateErr != "" {
				ui.Row(c.Key("isl-translate-err")).Gap(6).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(6, 6).Radius(3).Background(pal.IslandError).Shrink(0)
					ui.Text(c, a.t("island.translateFailed", nil)).
						FontSize(ts.Caption()).FontWeight(650).TextColor(pal.IslandError).SingleLine()
				})
			}

			// Keep notices open preference toggle (WCAG 2.2 Technique G198).
			keepLabel := a.t("island.keepNoticesOpen", nil)
			keepBtn := focusableButtonRow(c.Key("isl-keep-notices"), pal, keepLabel).
				MinHeight(ts.Px(24)).Padding(ts.Px(3), ts.Px(8)).Radius(8).Gap(8).AlignItems(ui.Center).
				Checked(a.keepNoticesOpen).AccessSelected(a.keepNoticesOpen)
			if keepBtn.Hovered() {
				keepBtn.Background(pal.IslandBar)
			}
			keepBtn.Children(func() {
				stateText := a.t("value.off", nil)
				pillBg := pal.IslandBar
				pillInk := pal.IslandMute
				if a.keepNoticesOpen {
					stateText = a.t("value.on", nil)
					pillBg = pal.Caramel
					pillInk = pal.CaramelInk
				}
				ui.Text(c, keepLabel).FontSize(ts.Caption()).TextColor(pal.IslandMute).Grow(1).SingleLine()
				ui.Box(c).Padding(ts.Px(2), ts.Px(7)).Radius(999).Background(pillBg).Children(func() {
					ui.Text(c, stateText).FontSize(ts.Micro()).FontWeight(700).TextColor(pillInk).SingleLine()
				})
			})
			if keepBtn.Clicked() {
				a.keepNoticesOpen = !a.keepNoticesOpen
				a.saveUserPrefs()
			}

			// Disable single-key shortcuts preference toggle (WCAG 2.2 SC 2.1.4 / Technique G217).
			shortcutsLabel := a.t("island.disableSingleKeyShortcuts", nil)
			shortcutsBtn := focusableButtonRow(c.Key("isl-disable-single-key-shortcuts"), pal, shortcutsLabel).
				MinHeight(ts.Px(24)).Padding(ts.Px(3), ts.Px(8)).Radius(8).Gap(8).AlignItems(ui.Center).
				Checked(a.disableSingleKeyShortcuts).AccessSelected(a.disableSingleKeyShortcuts)
			if shortcutsBtn.Hovered() {
				shortcutsBtn.Background(pal.IslandBar)
			}
			shortcutsBtn.Children(func() {
				stateText := a.t("value.off", nil)
				pillBg := pal.IslandBar
				pillInk := pal.IslandMute
				if a.disableSingleKeyShortcuts {
					stateText = a.t("value.on", nil)
					pillBg = pal.Caramel
					pillInk = pal.CaramelInk
				}
				ui.Text(c, shortcutsLabel).FontSize(ts.Caption()).TextColor(pal.IslandMute).Grow(1).SingleLine()
				ui.Box(c).Padding(ts.Px(2), ts.Px(7)).Radius(999).Background(pillBg).Children(func() {
					ui.Text(c, stateText).FontSize(ts.Micro()).FontWeight(700).TextColor(pillInk).SingleLine()
				})
			})
			if shortcutsBtn.Clicked() {
				a.disableSingleKeyShortcuts = !a.disableSingleKeyShortcuts
				a.saveUserPrefs()
			}

			if !needsScroll {
				ui.Spacer(c)
			}

			ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
				refLabel := a.t("island.refreshNow", nil)
				refBg := pal.Caramel
				refInk := pal.CaramelInk
				if a.refreshing {
					refLabel = a.t("toolbar.refreshing", nil)
					refBg = pal.IslandBar
					refInk = pal.IslandGold
				} else if a.refreshErr != "" {
					refLabel = a.t("island.retryRefresh", nil)
				}
				ref := focusableButtonRow(c.Key("isl-refresh"), pal, refLabel).
					MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(14)).Radius(999).
					Background(refBg).Center().AutoFocus()
				applyTinyFade(ref)
				ref.Children(func() {
					ui.Text(c, refLabel).FontSize(ts.Control()).FontWeight(750).TextColor(refInk).SingleLine()
				})
				if ref.Clicked() && !a.refreshing {
					a.triggerRefresh(c, false)
				}

				if a.translateErr != "" && !a.translating {
					retryTrLabel := a.t("island.retryTranslate", nil)
					retryTr := focusableButtonRow(c.Key("isl-retry-translate"), pal, retryTrLabel).
						MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(12)).Radius(999).
						Background(pal.IslandBar).Border(1, pal.IslandGold.Alpha(0.4)).Center()
					applyTinyFade(retryTr)
					retryTr.Children(func() {
						ui.Text(c, retryTrLabel).FontSize(ts.Caption()).FontWeight(700).TextColor(pal.IslandGold).SingleLine()
					})
					if retryTr.Clicked() {
						a.translateErr = ""
						a.triggerTranslateMissing()
					}
				}

				ui.Spacer(c)

				cls := focusableButtonRow(c.Key("isl-close"), pal, a.t("island.close", nil)).
					MinHeight(ts.Px(32)).Padding(ts.Px(5), ts.Px(12)).Radius(999).
					Background(pal.IslandBar).Center()
				applyTinyFade(cls)
				cls.Children(func() {
					ui.Text(c, a.t("island.close", nil)).FontSize(ts.Control()).FontWeight(650).TextColor(pal.IslandMute).SingleLine()
				})
				if cls.Clicked() {
					a.closeIsland(c)
				}
			})
		}

		isl.Children(func() {
			if needsScroll {
				ui.Scroll(c.Key("isl-scroll")).TrackScroll(&a.islandScroll).Fill().Opacity(alpha).Children(func() {
					ui.Column(c).FillWidth().Padding(14, 20).Gap(7).Children(renderExpandedBody)
				})
			} else {
				ui.Column(c).Fill().Padding(14, 20).Gap(7).Opacity(alpha).Children(renderExpandedBody)
			}
		})

		if isl.PressedOutside() || isl.OverlayShortcut(0, ui.KeyEscape) {
			a.closeIsland(c)
		}
	})
}

type nixSnippet struct {
	key     string
	label   string
	command string
}

func (a *OverviewApp) packageNixSnippets(pkg Package) []nixSnippet {
	var snippets []nixSnippet
	if pkg.Local {
		if mod := strVal(pkg.Module); mod != "" {
			snippets = append(snippets, nixSnippet{
				key:     "module",
				label:   a.t("detail.copyModulePath", nil),
				command: mod,
			})
		}
		snippets = append(snippets, nixSnippet{
			key:     "attr",
			label:   a.t("detail.copyNixAttr", nil),
			command: "pkgs." + pkg.Pname,
		})
		return snippets
	}
	return []nixSnippet{
		{
			key:     "shell",
			label:   a.t("detail.copyNixShell", nil),
			command: "nix-shell -p " + pkg.Pname,
		},
		{
			key:     "attr",
			label:   a.t("detail.copyNixAttr", nil),
			command: "pkgs." + pkg.Pname,
		},
	}
}

// buildDetailSheet renders the Package Detail Sheet with Caramel Pudding's
// `cp-pop` 580ms elastic pop-up entrance.
func (a *OverviewApp) buildDetailSheet(c *ui.Context, pal Palette, winW float32) {
	ts := a.typeScale()
	pkg := *a.selectedPkg

	var op, dy, sx, sy float32 = 1, 0, 1, 1
	if !c.Preferences().ReduceMotion {
		const dur = 0.58
		t := float32(c.Now().Sub(a.sheetOpenAt).Seconds() / dur)
		if t < 1 {
			op, dy, sx, sy = evalPopEntrance(t)
			c.Invalidate()
		}
	}

	_, winH := c.Size()
	sheetW := min(ts.Px(600), winW-32)
	sheetMaxH := max(float32(240), winH-32)
	programs, mainProg := orderedPackagePrograms(pkg)
	srcDisplay, _, _, hasSource := a.packageSourceTarget(pkg)
	const maxCollapsedPrograms = 8

	ui.Overlay(c, func() {
		scrim := ui.Column(c.Key("detail-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(pal.Scrim).Center().Modal()

		scrim.Children(func() {
			sheet := ui.Column(c.Key("detail-sheet")).Width(sheetW).MaxHeight(sheetMaxH).Padding(22, 24).Gap(16).
				Radius(28).Background(pal.Card).Border(1, pal.Line).
				Shadow(0, 28, 56, -20, ui.RGBA(30, 14, 4, 0.52)).
				Opacity(op).Translate(0, dy).Scale(sx, sy).
				Role(ui.RoleDialog).Label(pkg.Pname)

			sheet.Children(func() {
				// Grab handle
				ui.Box(c).Width(42).Height(5).Shrink(0).Radius(9).Background(pal.Line).AlignSelf(ui.Center)

				ui.Scroll(c.Key("detail-sheet-scroll")).TrackScroll(&a.sheetScroll).FillWidth().Shrink(1).MinHeight(0).Children(func() {
					ui.Column(c).FillWidth().Gap(16).Children(func() {

						// Header row: large icon + title + version/local pills
						ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
							ui.Box(c).Size(58, 58).Shrink(0).Radius(18).
								Background(pal.Bg).Border(1, pal.Line).Center().Clip().Children(func() {
								a.renderPackageIcon(c, pal, pkg, 44)
							})
							ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
								ui.Text(c, pkg.Pname).FontSize(ts.SheetTitle()).FontWeight(800).TextColor(pal.Ink)
								ui.Row(c).Gap(6).Wrap().Children(func() {
									if v := strVal(pkg.Version); v != "" {
										ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Track).Children(func() {
											ui.Text(c, v).Font("monospace").FontSize(ts.Caption()).TextColor(pal.Mute)
										})
									}
									if pkg.Local {
										ui.Box(c).Padding(2, 9).Radius(999).Background(pal.LocalWash).Children(func() {
											ui.Text(c, a.t("detail.sourceLocal", nil)).FontSize(ts.Caption()).FontWeight(700).TextColor(pal.Local)
										})
									} else {
										ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Soft).Children(func() {
											ui.Text(c, a.t("detail.sourceNixpkgs", nil)).FontSize(ts.Caption()).FontWeight(650).TextColor(pal.SoftInk)
										})
									}
								})
							})
						})

						// Full untruncated description
						ui.Text(c, a.describe(pkg)).FontSize(ts.Body()).LineHeight(1.55).TextColor(pal.Ink).Selectable()

						// Metadata table well
						labelW := min(ts.Px(116), sheetW*0.32)
						ui.Column(c).Padding(12, 14).Gap(8).Radius(18).Background(pal.Bg).Border(1, pal.Line).Children(func() {
							metaRow := func(label, val string) {
								if val == "" {
									return
								}
								ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
									ui.Text(c, label).Width(labelW).Shrink(0).FontSize(ts.Control()).TextColor(pal.Mute)
									ui.Text(c, val).Font("monospace").FontSize(ts.Control()).TextColor(pal.Ink).Grow(1).MinWidth(0).Selectable()
								})
							}
							metaRow(a.t("detail.section", nil), a.t("sections."+pkg.Section, nil))
							metaRow(a.t("detail.installScope", nil), a.detailScopeLabel(pkg))
							if mod := strings.TrimSpace(strVal(pkg.Module)); mod != "" {
								ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
									ui.Text(c, a.t("detail.module", nil)).Width(labelW).Shrink(0).Padding(ts.Px(1), 0, 0, 0).FontSize(ts.Control()).TextColor(pal.Mute)
									modLink := applyFocusable(ui.Row(c.Key("sheet-module-link")), pal).
										Grow(1).MinWidth(0).Radius(6).Padding(ts.Px(1), 0).
										Cursor(ui.CursorPointer).Role(ui.RoleLink).Label(mod)
									if modLink.Hovered() || modLink.Focused() {
										modLink.Background(pal.Soft)
									}
									applyTinyFade(modLink)
									modLink.Children(func() {
										ui.Text(c, softWrapToken(mod)+" ↗").Font("monospace").FontSize(ts.Control()).FontWeight(600).TextColor(pal.SoftInk).MaxWidthPercent(100).MinWidth(0).Shrink(1)
									})
									if modLink.Clicked() {
										a.openModulePath(c, mod)
									}
								})
							}

							if len(programs) > 0 {
								ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
									ui.Text(c, a.t("detail.programs", nil)).Width(labelW).Shrink(0).Padding(ts.Px(3), 0, 0, 0).FontSize(ts.Control()).TextColor(pal.Mute)
									ui.Row(c).Grow(1).MinWidth(0).Gap(6).Wrap().Children(func() {
										visible := programs
										collapsed := len(programs) > maxCollapsedPrograms && !a.sheetProgramsExpanded
										if collapsed {
											visible = programs[:maxCollapsedPrograms]
										}
										for _, prog := range visible {
											pName := prog
											isMain := mainProg != "" && pName == mainProg
											bg := pal.Track
											fg := pal.Ink
											weight := 500
											if isMain {
												bg = pal.Soft
												fg = pal.SoftInk
												weight = 750
											}
											chip := focusableButtonBox(c.Key("sheet-prog-"+pName), pal, pName).
												Padding(ts.Px(3), ts.Px(9)).Radius(999).Background(bg)
											if chip.Hovered() || chip.Focused() {
												if isMain {
													chip.Border(1, pal.Caramel)
												} else {
													chip.Border(1, pal.LineHover)
												}
											}
											applyTinyFade(chip)
											chip.Children(func() {
												ui.Text(c, pName).Font("monospace").FontSize(ts.Caption()).FontWeight(weight).TextColor(fg).SingleLine()
											})
											if chip.Clicked() {
												a.copyAndFlash(c, pName)
											}
										}
										if len(programs) > maxCollapsedPrograms {
											toggleKey := "sheet-prog-less"
											toggleLabel := a.t("detail.showLessPrograms", nil)
											if collapsed {
												toggleKey = "sheet-prog-more"
												toggleLabel = a.t("detail.showMorePrograms", map[string]any{"count": len(programs) - maxCollapsedPrograms})
											}
											toggleBtn := focusableButtonBox(c.Key(toggleKey), pal, toggleLabel).
												Padding(ts.Px(3), ts.Px(9)).Radius(999).Background(pal.Card).Border(1, pal.Line)
											if toggleBtn.Hovered() || toggleBtn.Focused() {
												toggleBtn.Background(pal.CardHover)
											}
											applyTinyFade(toggleBtn)
											toggleBtn.Children(func() {
												ui.Text(c, toggleLabel).FontSize(ts.Caption()).FontWeight(600).TextColor(pal.Mute).SingleLine()
											})
											if toggleBtn.Clicked() {
												a.sheetProgramsExpanded = collapsed
											}
										}
									})
								})
							}

							if srcDisplay != "" {
								if hasSource {
									ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
										ui.Text(c, a.t("detail.source", nil)).Width(labelW).Shrink(0).Padding(ts.Px(1), 0, 0, 0).FontSize(ts.Control()).TextColor(pal.Mute)
										srcLink := applyFocusable(ui.Row(c.Key("sheet-source-link")), pal).
											Grow(1).MinWidth(0).Radius(6).Padding(ts.Px(1), 0).
											Cursor(ui.CursorPointer).Role(ui.RoleLink).Label(srcDisplay)
										if srcLink.Hovered() || srcLink.Focused() {
											srcLink.Background(pal.Soft)
										}
										applyTinyFade(srcLink)
										srcLink.Children(func() {
											ui.Text(c, srcDisplay+" ↗").Font("monospace").FontSize(ts.Control()).FontWeight(600).TextColor(pal.SoftInk)
										})
										if srcLink.Clicked() {
											a.openPackageSource(c, pkg)
										}
									})
								} else {
									metaRow(a.t("detail.source", nil), srcDisplay)
								}
							}

							metaRow(a.t("detail.license", nil), strings.Join(pkg.License, ", "))
							metaRow(a.t("detail.homepage", nil), strVal(pkg.Homepage))
						})

						// Copyable Nix snippets
						if snippets := a.packageNixSnippets(pkg); len(snippets) > 0 {
							ui.Column(c).Gap(8).Children(func() {
								ui.Text(c, a.t("detail.nixSnippets", nil)).FontSize(ts.Control()).FontWeight(700).TextColor(pal.Mute)
								for _, snip := range snippets {
									s := snip
									ui.Row(c.Key("sheet-snip-"+s.key)).Padding(ts.Px(8), ts.Px(12)).Gap(10).Radius(14).
										Background(pal.Bg).Border(1, pal.Line).AlignItems(ui.Center).
										Children(func() {
											ui.Text(c, s.command).Font("monospace").FontSize(ts.Control()).
												TextColor(pal.Ink).Grow(1).Shrink(1).MinWidth(0).Selectable()
											btn := a.tinyChipButton(c.Key("sheet-snip-copy-"+s.key), pal, s.label, false)
											if btn.Clicked() {
												a.copyAndFlash(c, s.command)
											}
										})
								}
							})
						}

						// Secondary detail actions (version copy, scenario filter, and View in Settings)
						ver := strVal(pkg.Version)
						matchedPanel, exactPanelMatch, hasSettingsMatch := a.matchingSettingsPanel(pkg)
						if ver != "" || pkg.Section != "" || hasSettingsMatch {
							ui.Row(c).Gap(8).Wrap().Children(func() {
								if ver != "" {
									verBtn := a.tinyChipButton(c.Key("sheet-copy-ver"), pal, a.t("detail.copyVersion", nil), false)
									if verBtn.Clicked() {
										a.copyAndFlash(c, pkg.Pname+" "+ver)
									}
								}
								if pkg.Section != "" {
									secBtn := a.tinyChipButton(c.Key("sheet-filter-sec"), pal, a.t("detail.filterSection", nil), false)
									if secBtn.Clicked() {
										a.viewMode = viewOverview
										a.sectionID = pkg.Section
										a.mainScroll.Y = 0
										a.closeDetailSheet(c)
									}
								}
								if hasSettingsMatch {
									setBtn := a.tinyChipButton(c.Key("sheet-view-settings"), pal, a.t("detail.viewInSettings", nil), true)
									if setBtn.Clicked() {
										a.viewMode = viewSettings
										a.sectionID = matchedPanel.Scenario
										if exactPanelMatch {
											a.query = matchedPanel.tag
											a.lastQuery = matchedPanel.tag
										} else {
											a.query = ""
											a.lastQuery = ""
										}
										a.resetMainScroll()
										a.closeDetailSheet(c)
									}
								}
							})
						}
					})
				})

				// Big tactile action buttons (Pudding tier!)
				ui.Row(c).Shrink(0).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
					desktopID := strVal(pkg.DesktopID)
					hasDesktopID := isSafeDesktopID(desktopID)
					hp := strVal(pkg.Homepage)
					hasHomepage := isSafeHomepageURL(hp)
					compactRow := hasDesktopID && hasHomepage
					btnPadX := ts.Px(14)
					closePadX := ts.Px(18)
					btnFontSize := ts.Body()
					if compactRow {
						btnPadX = ts.Px(11)
						closePadX = ts.Px(14)
					}

					type actionStyle struct {
						bg      ui.Color
						fg      ui.Color
						weight  int
						pudding float32
						shadow  bool
					}
					primaryStyle := actionStyle{bg: pal.Caramel, fg: pal.CaramelInk, weight: 750, pudding: 0.65, shadow: true}
					secondaryStyle := actionStyle{bg: pal.Track, fg: pal.Ink, weight: 700, pudding: 0.55}
					softStyle := actionStyle{bg: pal.Soft, fg: pal.SoftInk, weight: 700, pudding: 0.55}

					actionBtn := func(key, label string, style actionStyle, grow bool, padX float32, autoFocus bool, onClick func()) {
						btn := focusableButtonRow(c.Key(key), pal, label).
							Shrink(0).MinHeight(ts.Px(44)).Padding(ts.Px(8), padX).Radius(16).
							Background(style.bg).Center()
						if grow {
							btn.Grow(1)
						}
						if style.shadow {
							btn.Shadow(0, 10, 20, -10, pal.CarShadow)
						}
						if autoFocus {
							btn.AutoFocus()
						}
						applyPudding(c, btn, style.pudding)
						btn.Children(func() {
							ui.Text(c, label).FontSize(btnFontSize).FontWeight(style.weight).TextColor(style.fg).SingleLine()
						})
						if btn.Clicked() {
							onClick()
						}
					}

					if hasDesktopID {
						actionBtn("sheet-launch", a.t("detail.openApp", nil), primaryStyle, true, btnPadX, true, func() {
							a.launchAppAndFlash(c, desktopID, pkg.Pname)
						})
					}

					if hasHomepage {
						style := primaryStyle
						if hasDesktopID {
							style = secondaryStyle
						}
						actionBtn("sheet-open", a.t("detail.openHomepage", nil), style, !hasDesktopID, btnPadX, !hasDesktopID, func() {
							a.openURLAndFlash(c, hp)
						})
					}

					if hasSource {
						actionBtn("sheet-source", a.t("detail.openSource", nil), secondaryStyle, false, btnPadX, !hasDesktopID && !hasHomepage, func() {
							a.openPackageSource(c, pkg)
						})
					}

					actionBtn("sheet-copy", a.t("detail.copyName", nil), secondaryStyle, !hasDesktopID, btnPadX, !hasDesktopID && !hasHomepage && !hasSource, func() {
						a.copyAndFlash(c, pkg.Pname)
					})

					ui.Spacer(c)

					actionBtn("sheet-close", a.t("detail.close", nil), softStyle, false, closePadX, false, func() {
						a.closeDetailSheet(c)
					})
				})
			})

			if sheet.PressedOutside() || scrim.OverlayShortcut(0, ui.KeyEscape) {
				a.closeDetailSheet(c)
			}
		})
	})
}

// buildOptionSheet renders the Nix Option Detail Sheet for a curated Settings
// row, matching Caramel Pudding's elevated modal dialog pattern.
func (a *OverviewApp) buildOptionSheet(c *ui.Context, pal Palette, winW float32) {
	ts := a.typeScale()
	row := *a.selectedOption

	var op, dy, sx, sy float32 = 1, 0, 1, 1
	if !c.Preferences().ReduceMotion {
		const dur = 0.58
		t := float32(c.Now().Sub(a.optionSheetOpenAt).Seconds() / dur)
		if t < 1 {
			op, dy, sx, sy = evalPopEntrance(t)
			c.Invalidate()
		}
	}

	sheetW := min(ts.Px(600), winW-32)
	title := row.optionPath
	if title == "" {
		title = row.label
	}

	currentValStr := ""
	switch x := row.Value.(type) {
	case bool:
		if x {
			currentValStr = a.t("value.on", nil) + " (true)"
		} else {
			currentValStr = a.t("value.off", nil) + " (false)"
		}
	case codeValue:
		currentValStr = a.t("card.lines", map[string]any{"n": row.codeLines})
	case []string, []any, map[string]string, map[string]any:
		parts := make([]string, 0, len(row.tags))
		for _, tg := range row.tags {
			parts = append(parts, tg.pretty)
		}
		currentValStr = strings.Join(parts, ", ")
	default:
		currentValStr = row.scalarText
	}

	ui.Overlay(c, func() {
		scrim := ui.Column(c.Key("option-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(pal.Scrim).Center().Modal()

		scrim.Children(func() {
			sheet := ui.Column(c.Key("option-sheet")).Width(sheetW).Padding(22, 24).Gap(14).
				Radius(28).Background(pal.Card).Border(1, pal.Line).
				Shadow(0, 28, 56, -20, ui.RGBA(30, 14, 4, 0.52)).
				Opacity(op).Translate(0, dy).Scale(sx, sy).
				Role(ui.RoleDialog).Label(title)

			sheet.Children(func() {
				// Grab handle
				ui.Box(c).Width(42).Height(5).Radius(9).Background(pal.Line).AlignSelf(ui.Center)

				// Header: canonical option path + scope pill
				ui.Column(c).Gap(6).Children(func() {
					ui.Text(c, softWrapToken(title)).Font("monospace").FontSize(ts.SectionTitle()).FontWeight(800).TextColor(pal.Ink)
					ui.Row(c).Gap(8).AlignItems(ui.Center).Wrap().Children(func() {
						scopeBg := pal.Soft
						scopeInk := pal.SoftInk
						if row.scope == "home-manager" {
							scopeBg = pal.LocalWash
							scopeInk = pal.Local
						}
						ui.Box(c).Padding(2, 9).Radius(999).Background(scopeBg).Children(func() {
							ui.Text(c, a.optionScopeLabel(row.scope)).FontSize(ts.Caption()).FontWeight(700).TextColor(scopeInk).SingleLine()
						})
						if row.label != "" {
							ui.Text(c, row.label).FontSize(ts.BodySmall()).TextColor(pal.Mute)
						}
					})
				})

				// Description
				if row.description != "" {
					ui.Text(c, row.description).FontSize(ts.BodySmall()).LineHeight(1.5).TextColor(pal.Ink).Selectable()
				}

				// Metadata well
				labelW := min(ts.Px(116), sheetW*0.32)
				ui.Column(c).Padding(12, 14).Gap(8).Radius(18).Background(pal.Bg).Border(1, pal.Line).Children(func() {
					metaRow := func(label, val string) {
						if val == "" {
							return
						}
						ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
							ui.Text(c, label).Width(labelW).Shrink(0).FontSize(ts.Control()).TextColor(pal.Mute)
							ui.Text(c, softWrapToken(val)).Font("monospace").FontSize(ts.Control()).TextColor(pal.Ink).Grow(1).MinWidth(0).Selectable()
						})
					}
					metaRow(a.t("settings.optionPath", nil), row.optionPath)
					metaRow(a.t("settings.optionScope", nil), a.optionScopeLabel(row.scope))
					metaRow(a.t("settings.optionType", nil), row.optionType)
					metaRow(a.t("settings.optionDefault", nil), row.defaultVal)
					metaRow(a.t("settings.optionCurrent", nil), currentValStr)
					if row.panelTag != "" {
						ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
							ui.Text(c, a.t("detail.module", nil)).Width(labelW).Shrink(0).Padding(1, 0, 0, 0).FontSize(ts.Control()).TextColor(pal.Mute)
							modLink := applyFocusable(ui.Row(c.Key("opt-sheet-module")), pal).
								Grow(1).MinWidth(0).Radius(6).Padding(1, 0).
								Cursor(ui.CursorPointer).Role(ui.RoleLink).Label(row.panelTag)
							if modLink.Hovered() || modLink.Focused() {
								modLink.Background(pal.Soft)
							}
							applyTinyFade(modLink)
							modLink.Children(func() {
								ui.Text(c, softWrapToken(row.panelTag)+" ↗").Font("monospace").FontSize(ts.Control()).FontWeight(600).TextColor(pal.SoftInk).MaxWidthPercent(100).MinWidth(0).Shrink(1)
							})
							if modLink.Clicked() {
								a.openModulePath(c, row.panelTag)
							}
						})
					}
				})

				// Copyable Nix config snippet block
				if row.snippet != "" {
					ui.Column(c).Gap(6).Children(func() {
						ui.Text(c, a.t("settings.optionSnippet", nil)).FontSize(ts.Control()).FontWeight(700).TextColor(pal.Mute)
						ui.Box(c).Padding(10, 12).Radius(14).Background(pal.Bg).Border(1, pal.Line).Children(func() {
							ui.Text(c, row.snippet).Font("monospace").FontSize(ts.Caption()).LineHeight(1.45).TextColor(pal.Ink).Selectable()
						})
					})
				}

				// Action row
				ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
					if row.optionPath != "" {
						copyPathBtn := focusableButtonRow(c.Key("opt-sheet-copy-path"), pal, a.t("settings.copyPath", nil)).
							MinHeight(ts.Px(40)).Padding(ts.Px(6), ts.Px(14)).Radius(14).
							Background(pal.Caramel).Shadow(0, 10, 20, -10, pal.CarShadow).
							Center().AutoFocus()
						applyPudding(c, copyPathBtn, 0.60)
						copyPathBtn.Children(func() {
							ui.Text(c, a.t("settings.copyPath", nil)).FontSize(ts.Action()).FontWeight(750).TextColor(pal.CaramelInk).SingleLine()
						})
						if copyPathBtn.Clicked() {
							a.copyAndFlash(c, row.optionPath)
						}
					}

					if row.snippet != "" {
						copySnipBtn := focusableButtonRow(c.Key("opt-sheet-copy-snippet"), pal, a.t("settings.copySnippet", nil)).
							MinHeight(ts.Px(40)).Padding(ts.Px(6), ts.Px(14)).Radius(14).
							Background(pal.Track).Center()
						if row.optionPath == "" {
							copySnipBtn.AutoFocus()
						}
						applyPudding(c, copySnipBtn, 0.55)
						copySnipBtn.Children(func() {
							ui.Text(c, a.t("settings.copySnippet", nil)).FontSize(ts.Action()).FontWeight(700).TextColor(pal.Ink).SingleLine()
						})
						if copySnipBtn.Clicked() {
							a.copyAndFlash(c, row.snippet)
						}
					}

					ui.Spacer(c)

					closeBtn := focusableButtonRow(c.Key("opt-sheet-close"), pal, a.t("detail.close", nil)).
						MinHeight(ts.Px(40)).Padding(ts.Px(6), ts.Px(16)).Radius(14).
						Background(pal.Soft).Center()
					if row.optionPath == "" && row.snippet == "" {
						closeBtn.AutoFocus()
					}
					applyPudding(c, closeBtn, 0.55)
					closeBtn.Children(func() {
						ui.Text(c, a.t("detail.close", nil)).FontSize(ts.Action()).FontWeight(700).TextColor(pal.SoftInk).SingleLine()
					})
					if closeBtn.Clicked() {
						a.closeOptionSheet(c)
					}
				})
			})

			if sheet.PressedOutside() || scrim.OverlayShortcut(0, ui.KeyEscape) {
				a.closeOptionSheet(c)
			}
		})
	})
}

// buildContextMenu renders Caramel Pudding's `cp-menu` context menu growing
// from the pointer's origin on right-click.
func (a *OverviewApp) buildContextMenu(c *ui.Context, pal Palette, winW float32) {
	ts := a.typeScale()
	pkg := *a.menuPkg
	_, winH := c.Size()
	_, _, _, hasSource := a.packageSourceTarget(pkg)
	hasVersion := strVal(pkg.Version) != ""
	hasHomepage := isSafeHomepageURL(strVal(pkg.Homepage))

	menuItems := 2
	if hasVersion {
		menuItems++
	}
	if hasHomepage {
		menuItems++
	}
	if hasSource {
		menuItems++
	}

	desktopID := strVal(pkg.DesktopID)
	hasDesktopID := isSafeDesktopID(desktopID)
	if hasDesktopID {
		menuItems++
	}

	menuW := min(ts.Px(196), winW-24)
	menuH := ts.Px(float32(menuItems*38 + 14))
	x := a.menuX
	y := a.menuY
	if x+menuW > winW-12 {
		x = winW - menuW - 12
	}
	if x < 12 {
		x = 12
	}
	if y+menuH > winH-12 {
		y = winH - menuH - 12
	}
	if y < 12 {
		y = 12
	}

	var op, sx, sy float32 = 1, 1, 1
	if !c.Preferences().ReduceMotion {
		const dur = 0.60
		t := float32(c.Now().Sub(a.menuOpenAt).Seconds() / dur)
		if t < 1 {
			op, sx, sy = evalMenuEntrance(t)
			c.Invalidate()
		}
	}

	ui.Overlay(c, func() {
		menu := ui.Column(c.Key("ctx-menu")).Absolute().Left(x).Top(y).
			Width(menuW).Padding(6).Gap(2).Radius(18).
			Background(pal.Card).Border(1, pal.Line).
			Shadow(0, 20, 42, -16, ui.RGBA(40, 20, 5, 0.48)).
			TransformOrigin(0, 0).Opacity(op).Scale(sx, sy).
			Role(ui.RoleMenu).Modal().FocusGroup(ui.Vertical)

		firstItem := true
		item := func(key, label string, onClick func()) {
			row := applyFocusable(ui.Row(c.Key("mi-"+key)), pal).MinHeight(ts.Px(36)).Padding(ts.Px(6), ts.Px(12)).Radius(12).
				AlignItems(ui.Center).Cursor(ui.CursorPointer).Role(ui.RoleMenuItem).Label(label)
			if firstItem {
				row.AutoFocus()
				firstItem = false
			}
			if row.Hovered() || row.Focused() {
				row.Background(pal.Soft)
			}
			applyTinyFade(row)
			row.Children(func() {
				ui.Text(c, label).FontSize(ts.Action()).FontWeight(600).TextColor(pal.Ink)
			})
			if row.Clicked() {
				onClick()
				a.closeContextMenu(c)
			}
		}

		menu.Children(func() {
			if hasDesktopID {
				item("launch", a.t("menu.openApp", nil), func() {
					a.launchAppAndFlash(c, desktopID, pkg.Pname)
				})
			}
			item("copy-name", a.t("menu.copyName", nil), func() {
				a.copyAndFlash(c, pkg.Pname)
			})
			if hasVersion {
				v := strVal(pkg.Version)
				item("copy-ver", a.t("menu.copyVersion", nil), func() {
					a.copyAndFlash(c, pkg.Pname+" "+v)
				})
			}
			if hasHomepage {
				hp := strVal(pkg.Homepage)
				item("open-hp", a.t("menu.openHomepage", nil), func() {
					a.openURLAndFlash(c, hp)
				})
			}
			if hasSource {
				item("open-src", a.t("menu.openSource", nil), func() {
					a.openPackageSource(c, pkg)
				})
			}
			item("shelf", a.t("menu.viewShelf", nil), func() {
				a.viewMode = viewOverview
				a.sectionID = pkg.Section
				a.resetMainScroll()
			})
		})

		if menu.PressedOutside() || menu.OverlayShortcut(0, ui.KeyEscape) {
			a.closeContextMenu(c)
		}
	})
}

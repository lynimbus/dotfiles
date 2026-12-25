package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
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
	empty      bool
	label      string
	haystack   string
	codeBody   string
	codeLines  int
	tags       []settingTag
	scalarRaw  string
	scalarText string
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
	desc     string
	haystack string
}

type pkgIndexCache struct {
	snap        *Snapshot
	locale      string
	autoDescVer uint64
	sections    [][]pkgIndexEntry
	descByKey   map[pkgKey]string
}

type filteredSectionsCache struct {
	valid       bool
	snap        *Snapshot
	locale      string
	autoDescVer uint64
	sectionID   string
	query       string
	localOnly   bool
	sections    []Section
	shown       int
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

	locale    string
	themeMode ThemeMode
	viewMode  activeView
	sectionID string // "" means all sections
	query     string
	localOnly bool

	// Live refresh & translation state
	refreshing          bool
	refreshErr          string
	refreshErrDismissed bool
	refreshedAt         time.Time
	snapshotLive        bool
	keepNoticesOpen     bool
	translating         bool
	translateDone       int
	translateTotal      int
	translateErr        string

	// Interactive widgets & scroll state
	mainScroll   ui.ScrollState
	sideScroll   ui.ScrollState
	searchHandle ui.Handle
	overlayFocus *overlayFocusManager
	fishCodeOpen bool
	selectedPkg  *Package
	sheetOpenAt  time.Time
	menuPkg      *Package
	menuOpenAt   time.Time
	menuX, menuY float32
	lastWinTitle string
	persistPrefs bool

	// Caramel Pudding motion controllers
	island       *CaramelIsland
	viewCaramel  *CaramelGroup
	langCaramel  *CaramelGroup
	shelfCaramel *CaramelGroup

	// Memoized per-frame caches
	cachedTheme      *ui.Theme
	cachedPal        Palette
	cachedThemeDark  bool
	pkgIndex         pkgIndexCache
	filteredSecCache filteredSectionsCache
	settingsCache    settingsPanelsCache
	filteredSetCache filteredSettingsCache

	// Optional hooks for tests.
	refreshFunc     func(ctx context.Context) (*Snapshot, error)
	onRefreshDone   func()
	translateFunc   func(ctx context.Context, text string) (string, error)
	onTranslateDone func()
}

//go:embed icon.svg
var embeddedAppIcon []byte

func newOverviewApp(snap *Snapshot, tr *I18n, repoRoot string, refreshedAt time.Time, live bool, persist bool) *OverviewApp {
	prefs := UserPrefs{Theme: ThemeAuto}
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
		snap:            snap,
		tr:              tr,
		repoRoot:        repoRoot,
		appIconSVG:      appSVG,
		locale:          locale,
		themeMode:       prefs.Theme,
		keepNoticesOpen: prefs.KeepNoticesOpen,
		viewMode:        viewOverview,
		refreshedAt:     refreshedAt,
		snapshotLive:    live,
		persistPrefs:    persist,
		overlayFocus:    newOverlayFocusManager(),
		island:          newCaramelIsland(),
		viewCaramel:     newCaramelGroup(999),
		langCaramel:     newCaramelGroup(999),
		shelfCaramel:    newCaramelGroup(12),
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
		Locale:          a.locale,
		Theme:           a.themeMode,
		KeepNoticesOpen: a.keepNoticesOpen,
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
	descByKey := make(map[pkgKey]string, a.snap.Total)
	for i, sec := range a.snap.Sections {
		secLabel := a.t("sections."+sec.ID, nil)
		entries := make([]pkgIndexEntry, len(sec.Items))
		for j, pkg := range sec.Items {
			desc := a.describe(pkg)
			pkgSecLabel := secLabel
			if pkg.Section != sec.ID {
				pkgSecLabel = a.t("sections."+pkg.Section, nil)
			}
			hay := strings.ToLower(strings.Join([]string{
				pkg.Pname,
				strVal(pkg.Description),
				desc,
				strVal(pkg.Version),
				strVal(pkg.Module),
				pkg.Section,
				pkgSecLabel,
				strings.Join(pkg.License, " "),
			}, " "))
			entries[j] = pkgIndexEntry{
				desc:     desc,
				haystack: hay,
			}
			descByKey[pkgKey{section: pkg.Section, pname: pkg.Pname}] = desc
		}
		secs[i] = entries
	}
	a.pkgIndex = pkgIndexCache{
		snap:        a.snap,
		locale:      a.locale,
		autoDescVer: ver,
		sections:    secs,
		descByKey:   descByKey,
	}
	return &a.pkgIndex
}

func (a *OverviewApp) cachedPkgDescription(pkg Package) string {
	idx := a.ensurePkgIndex()
	if desc, ok := idx.descByKey[pkgKey{section: pkg.Section, pname: pkg.Pname}]; ok {
		return desc
	}
	return a.describe(pkg)
}

// matchesPkg matches the exact multi-word case-insensitive semantics of the
// original overview page, including localized descriptions.
func (a *OverviewApp) matchesPkg(pkg Package) bool {
	if a.localOnly && !pkg.Local {
		return false
	}
	if a.sectionID != "" && pkg.Section != a.sectionID {
		return false
	}
	q := strings.TrimSpace(a.query)
	if q == "" {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{
		pkg.Pname,
		strVal(pkg.Description),
		a.describe(pkg),
		strVal(pkg.Version),
		strVal(pkg.Module),
		pkg.Section,
		a.t("sections."+pkg.Section, nil),
		strings.Join(pkg.License, " "),
	}, " "))
	return containsAll(hay, strings.Fields(strings.ToLower(q)))
}

func (a *OverviewApp) filteredSections() ([]Section, int) {
	ver := a.tr.AutoDescVersion()
	if a.filteredSecCache.valid &&
		a.filteredSecCache.snap == a.snap &&
		a.filteredSecCache.locale == a.locale &&
		a.filteredSecCache.autoDescVer == ver &&
		a.filteredSecCache.sectionID == a.sectionID &&
		a.filteredSecCache.query == a.query &&
		a.filteredSecCache.localOnly == a.localOnly {
		return a.filteredSecCache.sections, a.filteredSecCache.shown
	}

	idx := a.ensurePkgIndex()
	words := strings.Fields(strings.ToLower(strings.TrimSpace(a.query)))
	out := make([]Section, 0, len(a.snap.Sections))
	shown := 0
	for i, sec := range a.snap.Sections {
		if a.sectionID != "" && sec.ID != a.sectionID {
			continue
		}
		entries := idx.sections[i]
		items := make([]Package, 0, len(sec.Items))
		for j, pkg := range sec.Items {
			if a.localOnly && !pkg.Local {
				continue
			}
			if a.sectionID != "" && pkg.Section != a.sectionID {
				continue
			}
			if len(words) > 0 && !containsAll(entries[j].haystack, words) {
				continue
			}
			items = append(items, pkg)
		}
		if len(items) > 0 {
			out = append(out, Section{ID: sec.ID, Label: sec.Label, Items: items})
			shown += len(items)
		}
	}
	a.filteredSecCache = filteredSectionsCache{
		valid:       true,
		snap:        a.snap,
		locale:      a.locale,
		autoDescVer: ver,
		sectionID:   a.sectionID,
		query:       a.query,
		localOnly:   a.localOnly,
		sections:    out,
		shown:       shown,
	}
	return out, shown
}

func (a *OverviewApp) openDetailSheet(c *ui.Context, pkg Package, trigger *ui.Handle) {
	pCopy := pkg
	a.selectedPkg = &pCopy
	a.sheetOpenAt = c.Now()
	a.menuPkg = nil
	a.overlayFocus.capture(trigger)
}

func (a *OverviewApp) closeDetailSheet(c *ui.Context) {
	if a.selectedPkg == nil {
		return
	}
	a.selectedPkg = nil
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
	h := 168.0
	if a.refreshErr != "" {
		h += 116
	} else if a.island.noticeText != "" {
		h += 38
	}
	if a.translating || a.translateErr != "" {
		h += 36
	}
	return h
}

func (a *OverviewApp) openIsland(c *ui.Context, winW, winH float32) {
	a.overlayFocus.capture(&a.overlayFocus.islandHandle)
	a.island.ToggleWithSize(c, winW, winH, a.expandedIslandHeight())
}

func (a *OverviewApp) closeIsland(c *ui.Context) {
	if !a.island.expanded {
		return
	}
	a.island.Collapse(c)
	a.overlayFocus.scheduleRestore(c)
}

func (a *OverviewApp) view(c *ui.Context) {
	a.viewMu.Lock()
	defer a.viewMu.Unlock()

	// Read desktop dark preference before setting the frame's Caramel theme.
	systemDark := c.Theme().Dark
	isDark := systemDark
	switch a.themeMode {
	case ThemeLight:
		isDark = false
	case ThemeDark:
		isDark = true
	}
	if a.cachedTheme == nil || a.cachedThemeDark != isDark {
		a.cachedPal = paletteFor(isDark)
		a.cachedTheme = buildUITheme(a.cachedPal)
		a.cachedThemeDark = isDark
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
	if c.Shortcut(ui.Cmd, ui.KeyF) {
		a.searchHandle.Focus(c)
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
		case a.island.expanded:
			a.closeIsland(c)
		case a.query != "":
			a.query = ""
		}
	}

	a.island.Step(c)

	winW, winH := c.Size()
	narrow := winW < 860

	// Root frame background.
	c.Root().Background(pal.Bg)

	if narrow {
		a.buildNarrowLayout(c, pal, winW)
	} else {
		a.buildWideLayout(c, pal, winW)
	}

	// Floating overlays: Caramel Island (top center), Detail Sheet (cp-pop),
	// and right-click Context Menu (cp-menu).
	a.buildIslandOverlay(c, pal, winW, winH)
	if a.selectedPkg != nil {
		a.buildDetailSheet(c, pal, winW)
	}
	if a.menuPkg != nil {
		a.buildContextMenu(c, pal, winW)
	}
	a.overlayFocus.flushRestore(c, a.menuPkg != nil || a.selectedPkg != nil || a.island.expanded)
}

func (a *OverviewApp) buildWideLayout(c *ui.Context, pal Palette, winW float32) {
	const sideW = float32(254)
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
			a.buildTopBar(c, pal, false)
			a.buildMainScroll(c, pal, mainW)
		})
	})
}

func (a *OverviewApp) buildNarrowLayout(c *ui.Context, pal Palette, winW float32) {
	ui.Column(c).Fill().Children(func() {
		a.buildTopBar(c, pal, true)
		// Horizontal view + shelf navigation bar on narrow viewports.
		ui.Column(c).Padding(8, 16, 8, 16).Gap(8).
			Background(pal.Rail).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
			Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Width(186).Shrink(0).Children(func() {
						a.buildViewSwitcher(c, pal)
					})
					ui.Spacer(c)
					a.buildLangSwitcher(c, pal)
				})
				a.buildShelfNavHorizontal(c, pal)
			})
		a.buildMainScroll(c, pal, winW)
	})
}

func (a *OverviewApp) buildSidebarHeader(c *ui.Context, pal Palette) {
	ui.Row(c).Padding(18, 16, 12, 16).Gap(11).AlignItems(ui.Center).Children(func() {
		mark := ui.Box(c).Size(40, 40).Shrink(0).Radius(13).
			Background(pal.Card).Border(1, pal.Line).
			Shadow(0, 6, 14, -4, pal.Shadow).Center()
		mark.Children(func() {
			if a.appIconSVG != nil {
				ui.Image(c, a.appIconSVG).Size(32, 32).Fit(ui.Contain)
			} else {
				ui.Text(c, strings.ToUpper(a.snap.Meta.Hostname[:1])).Bold().FontSize(16).TextColor(pal.Caramel)
			}
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
			ui.Text(c, a.snap.Meta.Hostname).FontSize(16).FontWeight(750).TextColor(pal.Ink).SingleLine()
			ui.Textf(c, "%s · %s", a.snap.Meta.System, a.snap.Meta.StateVersion).
				Font("monospace").FontSize(11).TextColor(pal.Mute).SingleLine()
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

// buildViewSwitcher renders the Installed / Settings Caramel segmented control.
func (a *OverviewApp) buildViewSwitcher(c *ui.Context, pal Palette) {
	activeIdx := 0
	if a.viewMode == viewSettings {
		activeIdx = 1
	}
	a.viewCaramel.Sync(c, activeIdx)

	items := []struct {
		label string
		mode  activeView
	}{
		{a.t("nav.installed", nil), viewOverview},
		{a.t("nav.settings", nil), viewSettings},
	}

	row := ui.Row(c.Key("view-seg")).Padding(4).Gap(4).Radius(999).
		Background(pal.Track).Role(ui.RoleTabList).FocusGroup(ui.Horizontal)
	a.viewCaramel.RecordRow(row)
	sheen := ui.RGBA(255, 248, 232, 0.24)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		a.viewCaramel.Paint(p, r, pal.Caramel, sheen, c.Preferences().ReduceMotion)
	})
	row.Children(func() {
		for idx, it := range items {
			mix := a.viewCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.CaramelInk, mix)
			btn := applyFocusable(ui.Row(c.Key(string(it.mode))), pal).Grow(1).Height(34).Radius(999).Center().
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(it.label).AccessSelected(idx == activeIdx)
			if btn.Pressed() && idx != activeIdx {
				btn.Opacity(0.72)
			}
			a.viewCaramel.RecordItem(c, idx, btn)
			btn.Children(func() {
				ui.Text(c, it.label).FontSize(13).FontWeight(700).TextColor(ink).SingleLine()
			})
			if btn.Clicked() {
				a.viewMode = it.mode
				a.mainScroll.Y = 0
			}
		}
	})
}

// buildLangSwitcher renders the language Caramel segmented control.
func (a *OverviewApp) buildLangSwitcher(c *ui.Context, pal Palette) {
	langs := a.tr.Languages()
	activeIdx := 0
	for i, l := range langs {
		if l.Code == a.locale {
			activeIdx = i
			break
		}
	}
	a.langCaramel.Sync(c, activeIdx)

	row := ui.Row(c.Key("lang-seg")).Padding(3).Gap(3).Radius(999).
		Background(pal.Track).Role(ui.RoleTabList).Label(a.t("lang.label", nil)).FocusGroup(ui.Horizontal)
	a.langCaramel.RecordRow(row)
	sheen := ui.RGBA(255, 250, 240, 0.14)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		a.langCaramel.Paint(p, r, pal.Soft, sheen, c.Preferences().ReduceMotion)
	})
	row.Children(func() {
		for idx, lang := range langs {
			mix := a.langCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.SoftInk, mix)
			btn := applyFocusable(ui.Row(c.Key("lang-"+lang.Code)), pal).Grow(1).Height(30).Padding(0, 10).Radius(999).Center().
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(lang.Name).AccessSelected(idx == activeIdx)
			if btn.Pressed() && idx != activeIdx {
				btn.Opacity(0.72)
			}
			a.langCaramel.RecordItem(c, idx, btn)
			btn.Children(func() {
				ui.Text(c, lang.Name).FontSize(12).FontWeight(650).TextColor(ink).SingleLine()
			})
			if btn.Clicked() {
				a.setLocale(lang.Code)
			}
		}
	})
}

// buildShelfNavVertical renders the vertical caramel scenario list in the sidebar.
func (a *OverviewApp) buildShelfNavVertical(c *ui.Context, pal Palette) {
	ui.Text(c, a.t("nav.scenarios", nil)).FontSize(10.5).FontWeight(700).
		LetterSpacing(0.8).TextColor(pal.Dim).Padding(6, 10, 0, 10)

	type shelfItem struct {
		id    string
		label string
		count int
	}
	shelves := make([]shelfItem, 0, len(a.snap.Sections)+1)
	if a.viewMode == viewSettings {
		allPanels, counts := a.cachedSettingsPanels()
		shelves = append(shelves, shelfItem{
			id:    "",
			label: a.t("nav.allSections", nil),
			count: len(allPanels),
		})
		for _, sec := range a.snap.Sections {
			shelves = append(shelves, shelfItem{
				id:    sec.ID,
				label: a.t("sections."+sec.ID, nil),
				count: counts[sec.ID],
			})
		}
	} else {
		shelves = append(shelves, shelfItem{
			id:    "",
			label: a.t("nav.allSections", nil),
			count: a.snap.Meta.PackageCount,
		})
		for _, sec := range a.snap.Sections {
			shelves = append(shelves, shelfItem{
				id:    sec.ID,
				label: a.t("sections."+sec.ID, nil),
				count: len(sec.Items),
			})
		}
	}

	activeIdx := 0
	for i, s := range shelves {
		if s.id == a.sectionID {
			activeIdx = i
			break
		}
	}

	a.shelfCaramel.Sync(c, activeIdx)

	col := ui.Column(c.Key("shelf-nav-v")).Gap(3).Role(ui.RoleTabList).FocusGroup(ui.Vertical)
	a.shelfCaramel.RecordRow(col)
	sheen := ui.RGBA(255, 250, 240, 0.14)
	col.Draw(func(p *ui.Painter, r ui.Rect) {
		a.shelfCaramel.Paint(p, r, pal.Soft, sheen, c.Preferences().ReduceMotion)
	})
	col.Children(func() {
		for idx, s := range shelves {
			mix := a.shelfCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.SoftInk, mix)
			countInk := pal.Dim.Mix(pal.SoftInk, mix)

			btn := applyFocusable(ui.Row(c.Key("shelf-"+s.id)), pal).Height(34).Padding(0, 10).Radius(12).
				AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(s.label).
				AccessSelected(idx == activeIdx)
			if btn.Hovered() && idx != activeIdx {
				btn.Background(pal.Track.Alpha(0.55))
			}
			if btn.Pressed() && idx != activeIdx {
				btn.Opacity(0.72)
			}
			a.shelfCaramel.RecordItem(c, idx, btn)
			btn.Children(func() {
				w := 500
				if idx == activeIdx {
					w = 700
				}
				ui.Text(c, s.label).FontSize(13).FontWeight(w).TextColor(ink).Grow(1).SingleLine()
				ui.Textf(c, "%d", s.count).Font("monospace").FontSize(11).TextColor(countInk).SingleLine()
			})
			if btn.Clicked() {
				a.sectionID = s.id
				a.mainScroll.Y = 0
			}
		}
	})
}

// buildShelfNavHorizontal renders a wrapping Caramel pill strip for narrow
// viewports so every scenario stays visible with zero horizontal overflow.
func (a *OverviewApp) buildShelfNavHorizontal(c *ui.Context, pal Palette) {
	type shelfItem struct {
		id    string
		label string
		count int
	}
	shelves := make([]shelfItem, 0, len(a.snap.Sections)+1)
	if a.viewMode == viewSettings {
		allPanels, counts := a.cachedSettingsPanels()
		shelves = append(shelves, shelfItem{
			id:    "",
			label: a.t("nav.allSections", nil),
			count: len(allPanels),
		})
		for _, sec := range a.snap.Sections {
			shelves = append(shelves, shelfItem{
				id:    sec.ID,
				label: a.t("sections."+sec.ID, nil),
				count: counts[sec.ID],
			})
		}
	} else {
		shelves = append(shelves, shelfItem{
			id:    "",
			label: a.t("nav.allSections", nil),
			count: a.snap.Meta.PackageCount,
		})
		for _, sec := range a.snap.Sections {
			shelves = append(shelves, shelfItem{
				id:    sec.ID,
				label: a.t("sections."+sec.ID, nil),
				count: len(sec.Items),
			})
		}
	}

	activeIdx := 0
	for i, s := range shelves {
		if s.id == a.sectionID {
			activeIdx = i
			break
		}
	}
	a.shelfCaramel.Sync(c, activeIdx)

	row := ui.Row(c.Key("shelf-nav-h")).Gap(6).Wrap().Role(ui.RoleTabList).FocusGroup(ui.Horizontal)
	a.shelfCaramel.RecordRow(row)
	sheen := ui.RGBA(255, 250, 240, 0.14)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		a.shelfCaramel.Paint(p, r, pal.Soft, sheen, c.Preferences().ReduceMotion)
	})
	row.Children(func() {
		for idx, s := range shelves {
			mix := a.shelfCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.SoftInk, mix)
			border := pal.Line
			if idx == activeIdx {
				border = pal.Caramel.Alpha(0.35)
			}
			chip := applyFocusable(ui.Row(c.Key("hchip-"+s.id)), pal).Height(30).Padding(0, 11).Radius(999).
				AlignItems(ui.Center).Gap(6).Border(1, border).
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(s.label).AccessSelected(idx == activeIdx)
			if chip.Pressed() && idx != activeIdx {
				chip.Opacity(0.72)
			}
			a.shelfCaramel.RecordItem(c, idx, chip)
			chip.Children(func() {
				ui.Text(c, s.label).FontSize(12.5).FontWeight(650).TextColor(ink).SingleLine()
				ui.Textf(c, "%d", s.count).Font("monospace").FontSize(10.5).TextColor(ink.Alpha(0.78)).SingleLine()
			})
			if chip.Clicked() {
				a.sectionID = s.id
				a.mainScroll.Y = 0
			}
		}
	})
}

func (a *OverviewApp) buildTopBar(c *ui.Context, pal Palette, narrow bool) {
	// Top spacer keeps controls completely clear of the floating Caramel Island.
	padX := float32(28)
	if narrow {
		padX = 16
	}
	ui.Column(c).Padding(54, padX, 12, padX).Gap(10).
		Background(pal.Bg).BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).
		Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				// Search box (never pudding-animated: inputs stay rock-solid).
				sf := ui.SearchField(c.Key("search"), &a.query).
					Placeholder(a.t("search.placeholder", nil)).
					Label(a.t("search.placeholder", nil)).
					Grow(1).MinWidth(160).MaxWidth(520).Radius(14)
				sf.Bind(&a.searchHandle)

				ui.Spacer(c)

				// Refresh utility button (tiny tier: gentle opacity fade, no wobble).
				refLabel := a.t("toolbar.refresh", nil)
				if a.refreshing {
					refLabel = a.t("toolbar.refreshing", nil)
				}
				refBtn := a.tinyChipButton(c, pal, refLabel, a.refreshing)
				if refBtn.Clicked() {
					a.triggerRefresh(c, false)
				}

				if narrow {
					themeBtn := a.tinyChipButton(c, pal, a.themeLabel(), false)
					if themeBtn.Clicked() {
						a.cycleTheme()
					}
				}
			})
		})
}

func (a *OverviewApp) tinyChipButton(c *ui.Context, pal Palette, label string, active bool) ui.Element {
	bg := pal.Card
	ink := pal.Mute
	border := pal.Line
	if active {
		bg = pal.Soft
		ink = pal.SoftInk
		border = pal.Caramel.Alpha(0.45)
	}
	btn := focusableButtonRow(c, pal, label).Height(32).Padding(0, 12).Radius(999).Center().
		Background(bg).Border(1, border).Shrink(0)
	if btn.Hovered() && !active {
		btn.Border(1, pal.LineHover)
		ink = pal.Ink
	}
	applyTinyFade(btn)
	btn.Children(func() {
		ui.Text(c, label).FontSize(12).FontWeight(650).TextColor(ink).SingleLine()
	})
	return btn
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

	ui.Scroll(c.Key("main-scroll")).TrackScroll(&a.mainScroll).Grow(1).FillWidth().Children(func() {
		ui.Column(c).MaxWidth(1140+padX*2).Padding(22, padX, 56, padX).Gap(22).Children(func() {
			if a.refreshErr != "" && !a.refreshErrDismissed {
				a.buildRefreshErrorBanner(c, pal)
			}
			if a.viewMode == viewSettings {
				a.buildSettingsContent(c, pal, contentW)
			} else {
				a.buildOverviewContent(c, pal, contentW)
			}
		})
	})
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
	preview := truncateErrorPreview(a.refreshErr, 3, 240)
	ui.Column(c.Key("refresh-error-banner")).Padding(14, 16).Gap(10).Radius(18).
		Background(pal.ErrorWash).Border(1, pal.ErrorLine).Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(pal.Error).Shrink(0)
			ui.Text(c, a.t("error.refreshTitle", nil)).FontSize(14).FontWeight(750).TextColor(pal.Error)
		})
		ui.Text(c, a.t("error.staleSnapshot", nil)).FontSize(12.5).TextColor(pal.Mute)
		ui.Box(c).Padding(10, 12).Radius(12).Background(pal.Card).Border(1, pal.ErrorLine).Children(func() {
			ui.Text(c, preview).Font("monospace").FontSize(11.5).LineHeight(1.45).TextColor(pal.Ink).Selectable()
		})
		ui.Row(c).Gap(8).Wrap().AlignItems(ui.Center).Children(func() {
			retryLabel := a.t("error.retry", nil)
			retryBtn := focusableButtonRow(c.Key("err-banner-retry"), pal, retryLabel).
				Height(32).Padding(0, 14).Radius(999).
				Background(pal.Caramel).Center()
			applyTinyFade(retryBtn)
			retryBtn.Children(func() {
				ui.Text(c, retryLabel).FontSize(12).FontWeight(750).TextColor(pal.CaramelInk).SingleLine()
			})
			if retryBtn.Clicked() {
				a.triggerRefresh(c, false)
			}

			copyLabel := a.t("error.copy", nil)
			copyBtn := focusableButtonRow(c.Key("err-banner-copy"), pal, copyLabel).
				Height(32).Padding(0, 12).Radius(999).
				Background(pal.Card).Border(1, pal.ErrorLine).Center()
			if copyBtn.Hovered() {
				copyBtn.Border(1, pal.Error)
			}
			applyTinyFade(copyBtn)
			copyBtn.Children(func() {
				ui.Text(c, copyLabel).FontSize(12).FontWeight(650).TextColor(pal.Ink).SingleLine()
			})
			if copyBtn.Clicked() {
				a.copyAndFlash(c, a.refreshErr)
			}

			dismissLabel := a.t("error.dismiss", nil)
			dismissBtn := focusableButtonRow(c.Key("err-banner-dismiss"), pal, dismissLabel).
				Height(32).Padding(0, 12).Radius(999).
				Background(pal.Track).Center()
			applyTinyFade(dismissBtn)
			dismissBtn.Children(func() {
				ui.Text(c, dismissLabel).FontSize(12).FontWeight(650).TextColor(pal.Mute).SingleLine()
			})
			if dismissBtn.Clicked() {
				a.refreshErrDismissed = true
			}
		})
	})
}

func (a *OverviewApp) buildOverviewContent(c *ui.Context, pal Palette, contentW float32) {
	sections, shown := a.filteredSections()

	// Editorial Header
	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, a.t("overview.title", nil)).FontSize(28).FontWeight(800).
			LetterSpacing(-0.4).TextColor(pal.Ink)
		ui.Text(c, a.t("overview.lead", map[string]any{
			"count": a.snap.Meta.PackageCount,
			"local": a.snap.Meta.LocalCount,
			"host":  a.snap.Meta.Hostname,
		})).FontSize(14).TextColor(pal.Mute)
	})

	// 4 Pudding Metric Tiles
	tileCols := 4
	if contentW < 640 {
		tileCols = 2
	}
	ui.Grid(c).Columns(tileCols).Gap(12).Children(func() {
		a.metricTile(c, pal, "tile-pkgs", fmt.Sprint(a.snap.Meta.PackageCount), a.t("tile.packages", nil), false, false, func() {
			a.localOnly = false
			a.sectionID = ""
		})
		a.metricTile(c, pal, "tile-local", fmt.Sprint(a.snap.Meta.LocalCount), a.t("tile.local", nil), true, a.localOnly, func() {
			a.localOnly = !a.localOnly
		})
		a.metricTile(c, pal, "tile-nix", a.snap.Meta.NixpkgsRev, a.t("tile.nixpkgs", nil), false, false, func() {
			a.copyAndFlash(c, a.snap.Meta.NixpkgsRev)
		})
		a.metricTile(c, pal, "tile-state", a.snap.Meta.StateVersion, a.t("tile.state", nil), false, false, func() {
			a.copyAndFlash(c, a.snap.Meta.StateVersion)
		})
	})

	if shown == 0 {
		a.buildEmptyState(c, pal, a.t("empty.packages", nil))
		return
	}

	// Responsive card grid columns so cards never overflow horizontally.
	cols := 3
	if contentW < 920 {
		cols = 2
	}
	if contentW < 580 {
		cols = 1
	}

	for _, sec := range sections {
		ui.Column(c.Key("sec-" + sec.ID)).Gap(12).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.t("sections."+sec.ID, nil)).FontSize(17).FontWeight(750).TextColor(pal.Ink)
				ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Track).Children(func() {
					ui.Textf(c, "%d", len(sec.Items)).Font("monospace").FontSize(11).FontWeight(650).TextColor(pal.Mute)
				})
			})
			ui.Grid(c).Columns(cols).Gap(12).Children(func() {
				for _, pkg := range sec.Items {
					a.buildPackageCard(c, pal, pkg)
				}
			})
		})
	}

	// Footer
	ui.Box(c).Padding(16, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, a.t("foot.packages", map[string]any{
			"hm":     a.snap.Meta.HomeManagerRev,
			"system": a.snap.Meta.System,
		})).Font("monospace").FontSize(11.5).TextColor(pal.Dim)
	})
}

func (a *OverviewApp) metricTile(c *ui.Context, pal Palette, key, value, label string, accent, active bool, onClick func()) {
	bg := pal.Card
	if accent {
		bg = pal.Pudding
	}
	borderColor := pal.Line
	var borderW float32 = 1
	if active {
		borderColor = pal.Caramel
		borderW = 2
	}
	tile := focusableButtonColumn(c.Key(key), pal, value+" "+label).Padding(15, 17).Gap(4).Radius(22).
		Background(bg).Border(borderW, borderColor).
		Shadow(0, 10, 22, -12, pal.Shadow).
		Shadow(0, 2, 6, -2, pal.ShadowTight)
	if tile.Hovered() && !active {
		tile.Border(1, pal.LineHover)
	}
	applyPudding(c, tile, 0.60)
	tile.Children(func() {
		ui.Text(c, value).FontSize(24).FontWeight(800).LetterSpacing(-0.4).TextColor(pal.Ink).SingleLine()
		ui.Text(c, label).FontSize(11.5).FontWeight(650).LetterSpacing(0.4).TextColor(pal.Mute).SingleLine()
	})
	if tile.Clicked() && onClick != nil {
		onClick()
	}
}

func (a *OverviewApp) buildPackageCard(c *ui.Context, pal Palette, pkg Package) {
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
				ui.Text(c, pkg.Pname).FontSize(14.5).FontWeight(700).TextColor(pal.Ink).SingleLine()
				if v := strVal(pkg.Version); v != "" {
					ui.Box(c).Padding(1, 7).Radius(7).Background(pal.Track).Children(func() {
						ui.Text(c, v).Font("monospace").FontSize(10.5).TextColor(pal.Mute).SingleLine()
					})
				}
				if pkg.Local {
					ui.Box(c).Padding(1, 7).Radius(7).Background(pal.LocalWash).Children(func() {
						ui.Text(c, a.t("card.thisRepo", nil)).FontSize(10.5).FontWeight(700).TextColor(pal.Local).SingleLine()
					})
				}
			})

			// Description (2 lines max)
			ui.Text(c, a.cachedPkgDescription(pkg)).FontSize(12.5).LineHeight(1.42).TextColor(pal.Mute).MaxLines(2)

			// Footer: homepage + license
			hp := strVal(pkg.Homepage)
			lic := strings.Join(pkg.License, ", ")
			if hp != "" || lic != "" {
				ui.Row(c).Gap(6).AlignItems(ui.Center).MinWidth(0).Children(func() {
					if hp != "" {
						ui.Text(c, trimHomepage(hp)).Font("monospace").FontSize(10.5).
							TextColor(pal.SoftInk).SingleLine().Shrink(1)
					}
					if hp != "" && lic != "" {
						ui.Text(c, "·").FontSize(10.5).TextColor(pal.Dim)
					}
					if lic != "" {
						ui.Text(c, lic).Font("monospace").FontSize(10.5).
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
	ui.Text(c, monogramFor(pkg.Pname)).Font("monospace").FontSize(size * 0.44).FontWeight(750).TextColor(pal.Caramel)
}

func (a *OverviewApp) buildEmptyState(c *ui.Context, pal Palette, msg string) {
	ui.Column(c).Padding(36, 24).Gap(14).Radius(24).
		Background(pal.Card).Border(1, pal.Line).AlignItems(ui.Center).Children(func() {
		ui.Text(c, msg).FontSize(15).FontWeight(600).TextColor(pal.Mute)
		if a.query != "" || a.localOnly || a.sectionID != "" {
			resetBtn := focusableButtonRow(c.Key("reset-filters"), pal, a.t("empty.reset", nil)).Height(38).Padding(0, 18).Radius(14).
				Background(pal.Caramel).Center()
			applyPudding(c, resetBtn, 0.55)
			resetBtn.Children(func() {
				ui.Text(c, a.t("empty.reset", nil)).FontSize(13.5).FontWeight(700).TextColor(pal.CaramelInk)
			})
			if resetBtn.Clicked() {
				a.query = ""
				a.localOnly = false
				a.sectionID = ""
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
				{Key: "core.bootloader", Value: core.Bootloader},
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

func (a *OverviewApp) prepareSettingRow(r settingRow) settingRow {
	r.empty = isEmptySettingValue(r.Value)
	r.label = a.ts(r.Key)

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
	r.haystack = strings.ToLower(r.label + " " + r.Key + " " + raw)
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
			pan.Rows[j] = a.prepareSettingRow(pan.Rows[j])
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
		hay = a.prepareSettingRow(r).haystack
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
	panels := a.filteredSettingsPanels()
	narrowRows := contentW < 580

	ui.Column(c).Gap(4).Children(func() {
		ui.Text(c, a.t("settings.title", nil)).FontSize(28).FontWeight(800).
			LetterSpacing(-0.4).TextColor(pal.Ink)
		ui.Text(c, a.t("settings.lead", nil)).FontSize(14).TextColor(pal.Mute)
	})

	if len(panels) == 0 {
		a.buildEmptyState(c, pal, a.t("empty.settings", nil))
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
		ui.Column(c.Key("set-grp-" + grp.id)).Gap(12).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Text(c, a.t("sections."+grp.id, nil)).FontSize(17).FontWeight(750).TextColor(pal.Ink)
				ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Track).Children(func() {
					ui.Text(c, "modules/"+grp.id).Font("monospace").FontSize(11).FontWeight(650).TextColor(pal.Mute)
				})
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
						ui.Row(c).Padding(13, 18).Gap(10).AlignItems(ui.Center).
							BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
							ui.Box(c).Size(8, 8).Radius(4).Background(pal.Local).Shrink(0)
							ui.Text(c, title).FontSize(15).FontWeight(750).TextColor(pal.Ink)
							ui.Spacer(c)
							ui.Box(c).Padding(2, 9).Radius(8).Background(pal.Track).Children(func() {
								ui.Text(c, tag).Font("monospace").FontSize(11).TextColor(pal.Mute)
							})
						})

						// Panel Rows
						for i, r := range pan.Rows {
							var bw float32 = 1
							if i == len(pan.Rows)-1 {
								bw = 0
							}
							rowLabel := r.label
							if rowLabel == "" {
								rowLabel = a.ts(r.Key)
							}
							if narrowRows {
								ui.Column(c.Key(r.Key)).Padding(10, 18).Gap(4).
									BorderWidth(0, 0, bw, 0).BorderColor(pal.Line).Children(func() {
									ui.Text(c, rowLabel).Font("monospace").FontSize(12).TextColor(pal.Mute)
									a.renderSettingValue(c, pal, r)
								})
							} else {
								ui.Row(c.Key(r.Key)).Padding(10, 18).Gap(16).AlignItems(ui.Start).
									BorderWidth(0, 0, bw, 0).BorderColor(pal.Line).Children(func() {
									ui.Text(c, rowLabel).Width(210).Shrink(0).
										Font("monospace").FontSize(12.5).TextColor(pal.Mute)
									ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
										a.renderSettingValue(c, pal, r)
									})
								})
							}
						}
					})
			}
		})
	}

	ui.Box(c).Padding(16, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, a.t("foot.settings", nil)).Font("monospace").FontSize(11.5).TextColor(pal.Dim)
	})
}

func (a *OverviewApp) renderSettingValue(c *ui.Context, pal Palette, r settingRow) {
	switch x := r.Value.(type) {
	case codeValue:
		body, lineCount := r.codeBody, r.codeLines
		// Collapsible script block: intentionally NOT pudding-animated (Pitfall #9).
		ui.Column(c).Gap(8).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				marker := "▸ "
				if a.fishCodeOpen {
					marker = "▾ "
				}
				toggle := focusableButtonRow(c.Key("toggle-"+r.Key), pal, a.t("card.lines", map[string]any{"n": lineCount})).
					Padding(4, 10).Radius(10).Background(pal.Soft)
				applyTinyFade(toggle)
				toggle.Children(func() {
					ui.Text(c, marker+a.t("card.lines", map[string]any{"n": lineCount})).
						FontSize(12).FontWeight(650).TextColor(pal.SoftInk)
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
					ui.Text(c, body).Font("monospace").FontSize(11.5).LineHeight(1.48).TextColor(pal.Ink)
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
		ui.Text(c, label).FontSize(13).FontWeight(700).TextColor(color)

	case []string, []any, map[string]string, map[string]any:
		a.renderInlineTags(c, pal, r.tags)

	default:
		btn := focusableButtonBox(c.Key("val-"+r.Key), pal, r.scalarText).Radius(6)
		applyTinyFade(btn)
		btn.Children(func() {
			ui.Text(c, r.scalarText).Font("monospace").FontSize(12.5).TextColor(pal.Ink)
		})
		if btn.Clicked() {
			a.copyAndFlash(c, r.scalarRaw)
		}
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

func (a *OverviewApp) renderInlineTags(c *ui.Context, pal Palette, items []settingTag) {
	ui.Row(c).Gap(6).Wrap().Children(func() {
		for idx, item := range items {
			tag := focusableButtonBox(c.Key(fmt.Sprintf("tag-%d", idx)), pal, item.pretty).Padding(3, 9).Radius(9).
				Background(pal.Bg).Border(1, pal.Line)
			if tag.Hovered() {
				tag.Border(1, pal.LineHover)
			}
			applyTinyFade(tag)
			tag.Children(func() {
				ui.Text(c, item.pretty).Font("monospace").FontSize(11.5).TextColor(pal.Ink)
			})
			if tag.Clicked() {
				a.copyAndFlash(c, item.raw)
			}
		}
	})
}

// buildIslandOverlay renders the floating top-center CaramelIsland driven by
// three analytical damped springs (real W/H/R — never scaled!).
func (a *OverviewApp) buildIslandOverlay(c *ui.Context, pal Palette, winW, winH float32) {
	// Keep idle bean width neatly sized to current filter/host/status text.
	var pillText string
	var pillRight string
	maxIdleW := 290.0
	switch {
	case a.island.noticeText != "":
		pillText = a.island.noticeText
	case a.translating:
		pillText = a.t("island.translating", map[string]any{
			"done":  a.translateDone,
			"total": a.translateTotal,
		})
		maxIdleW = 340
	case a.translateErr != "":
		pillText = a.t("island.translateFailed", nil)
		maxIdleW = 340
	case a.viewMode == viewOverview && (a.query != "" || a.localOnly || a.sectionID != ""):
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

	if !a.island.expanded && a.island.noticeText == "" {
		wantW := float64(len([]rune(pillText+pillRight))*8 + 78)
		if wantW < 184 {
			wantW = 184
		}
		if wantW > maxIdleW {
			wantW = maxIdleW
		}
		if a.island.phase == islandStill && (wantW < a.island.final.W-6 || wantW > a.island.final.W+6) {
			a.island.bean.W = wantW
			a.island.To(islandShape{W: wantW, H: 34, R: 17}, false, c.Preferences().ReduceMotion, c.Now())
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

	baseLabel := a.snap.Meta.Hostname + " status island"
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
					ui.Text(c, pillText).FontSize(12.5).FontWeight(700).TextColor(pal.IslandInk).SingleLine()
					if pillRight != "" {
						ui.Spacer(c)
						ui.Text(c, pillRight).Font("monospace").FontSize(12).FontWeight(700).
							TextColor(pal.IslandGold).SingleLine()
					}
				})
			})
			if isl.Clicked() {
				a.openIsland(c, winW, winH)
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

		isl.Children(func() {
			ui.Column(c).Fill().Padding(14, 20).Gap(7).Opacity(alpha).Children(func() {
				ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(10, 10).Radius(5).Background(dotColor).Shrink(0)
					ui.Textf(c, "%s · %s", a.snap.Meta.Hostname, a.snap.Meta.StateVersion).
						FontSize(15).FontWeight(800).TextColor(pal.IslandInk).SingleLine()
					ui.Spacer(c)
					ui.Textf(c, "nix %s", a.snap.Meta.NixpkgsRev).
						Font("monospace").FontSize(11).TextColor(pal.IslandGold).SingleLine()
				})
				ui.Text(c, a.t("island.localRatio", map[string]any{
					"local": a.snap.Meta.LocalCount,
					"count": a.snap.Meta.PackageCount,
				})+" · "+snapSub).FontSize(12).TextColor(pal.IslandMute).SingleLine()

				// Caramel progress bar showing local derivations share
				ui.Box(c).Height(6).FillWidth().Radius(9).Background(pal.IslandBar).Clip().Children(func() {
					ui.Box(c).Height(6).WidthPercent(localRatio * 100).Radius(9).Background(pal.IslandGold)
				})

				if a.refreshErr != "" {
					errPreview := truncateErrorPreview(a.refreshErr, 2, 160)
					ui.Column(c.Key("isl-error-card")).Padding(8, 10).Gap(6).Radius(12).
						Background(pal.IslandBar).Border(1, pal.IslandError.Alpha(0.45)).Children(func() {
						ui.Text(c, a.t("island.refreshErrorTitle", nil)).
							FontSize(11.5).FontWeight(750).TextColor(pal.IslandError).SingleLine()
						ui.Text(c, errPreview).Font("monospace").FontSize(11).LineHeight(1.35).
							TextColor(pal.IslandInk).Selectable()
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							copyErrLabel := a.t("island.copyError", nil)
							copyBtn := focusableButtonRow(c.Key("isl-copy-err"), pal, copyErrLabel).
								Height(24).Padding(0, 10).Radius(999).
								Background(pal.IslandBg).Border(1, pal.IslandError.Alpha(0.35)).Center()
							applyTinyFade(copyBtn)
							copyBtn.Children(func() {
								ui.Text(c, copyErrLabel).FontSize(11).FontWeight(650).TextColor(pal.IslandInk).SingleLine()
							})
							if copyBtn.Clicked() {
								a.copyAndFlash(c, a.refreshErr)
							}

							dismissLabel := a.t("island.dismiss", nil)
							dismissBtn := focusableButtonRow(c.Key("isl-dismiss-err"), pal, dismissLabel).
								Height(24).Padding(0, 10).Radius(999).
								Background(pal.IslandBg).Center()
							applyTinyFade(dismissBtn)
							dismissBtn.Children(func() {
								ui.Text(c, dismissLabel).FontSize(11).FontWeight(650).TextColor(pal.IslandMute).SingleLine()
							})
							if dismissBtn.Clicked() {
								a.refreshErr = ""
								a.refreshErrDismissed = false
								a.island.DismissNotice(c)
							}
						})
					})
				} else if a.island.noticeText != "" {
					ui.Row(c.Key("isl-notice-row")).Padding(5, 10).Gap(8).Radius(10).
						Background(pal.IslandBar).AlignItems(ui.Center).Children(func() {
						ui.Text(c, a.island.noticeText).FontSize(11.5).TextColor(pal.IslandInk).Grow(1).SingleLine()
						dismissLabel := a.t("island.dismiss", nil)
						dismissBtn := focusableButtonRow(c.Key("isl-dismiss-notice"), pal, dismissLabel).
							Height(22).Padding(0, 8).Radius(999).Background(pal.IslandBg).Center()
						applyTinyFade(dismissBtn)
						dismissBtn.Children(func() {
							ui.Text(c, dismissLabel).FontSize(10.5).FontWeight(650).TextColor(pal.IslandMute).SingleLine()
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
						})).FontSize(11.5).FontWeight(650).TextColor(pal.IslandGold).SingleLine()
					})
				} else if a.translateErr != "" {
					ui.Row(c.Key("isl-translate-err")).Gap(6).AlignItems(ui.Center).Children(func() {
						ui.Box(c).Size(6, 6).Radius(3).Background(pal.IslandError).Shrink(0)
						ui.Text(c, a.t("island.translateFailed", nil)).
							FontSize(11.5).FontWeight(650).TextColor(pal.IslandError).SingleLine()
					})
				}

				// Keep notices open preference toggle (WCAG 2.2 Technique G198).
				keepLabel := a.t("island.keepNoticesOpen", nil)
				keepBtn := focusableButtonRow(c.Key("isl-keep-notices"), pal, keepLabel).
					Height(24).Padding(0, 8).Radius(8).Gap(8).AlignItems(ui.Center)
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
					ui.Text(c, keepLabel).FontSize(11.5).TextColor(pal.IslandMute).Grow(1).SingleLine()
					ui.Box(c).Padding(2, 7).Radius(999).Background(pillBg).Children(func() {
						ui.Text(c, stateText).FontSize(10.5).FontWeight(700).TextColor(pillInk).SingleLine()
					})
				})
				if keepBtn.Clicked() {
					a.keepNoticesOpen = !a.keepNoticesOpen
					a.saveUserPrefs()
				}

				ui.Spacer(c)

				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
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
						Height(32).Padding(0, 14).Radius(999).
						Background(refBg).Center().AutoFocus()
					applyTinyFade(ref)
					ref.Children(func() {
						ui.Text(c, refLabel).FontSize(12).FontWeight(750).TextColor(refInk).SingleLine()
					})
					if ref.Clicked() && !a.refreshing {
						a.triggerRefresh(c, false)
					}

					if a.translateErr != "" && !a.translating {
						retryTrLabel := a.t("island.retryTranslate", nil)
						retryTr := focusableButtonRow(c.Key("isl-retry-translate"), pal, retryTrLabel).
							Height(32).Padding(0, 12).Radius(999).
							Background(pal.IslandBar).Border(1, pal.IslandGold.Alpha(0.4)).Center()
						applyTinyFade(retryTr)
						retryTr.Children(func() {
							ui.Text(c, retryTrLabel).FontSize(11.5).FontWeight(700).TextColor(pal.IslandGold).SingleLine()
						})
						if retryTr.Clicked() {
							a.translateErr = ""
							a.triggerTranslateMissing()
						}
					}

					ui.Spacer(c)

					cls := focusableButtonRow(c.Key("isl-close"), pal, a.t("island.close", nil)).
						Height(32).Padding(0, 12).Radius(999).
						Background(pal.IslandBar).Center()
					applyTinyFade(cls)
					cls.Children(func() {
						ui.Text(c, a.t("island.close", nil)).FontSize(12).FontWeight(650).TextColor(pal.IslandMute).SingleLine()
					})
					if cls.Clicked() {
						a.closeIsland(c)
					}
				})
			})
		})

		if isl.PressedOutside() || isl.OverlayShortcut(0, ui.KeyEscape) {
			a.closeIsland(c)
		}
	})
}

// buildDetailSheet renders the Package Detail Sheet with Caramel Pudding's
// `cp-pop` 580ms elastic pop-up entrance.
func (a *OverviewApp) buildDetailSheet(c *ui.Context, pal Palette, winW float32) {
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

	sheetW := min(float32(520), winW-32)

	ui.Overlay(c, func() {
		scrim := ui.Column(c.Key("detail-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(pal.Scrim).Center().Modal()

		scrim.Children(func() {
			sheet := ui.Column(c.Key("detail-sheet")).Width(sheetW).Padding(22, 24).Gap(16).
				Radius(28).Background(pal.Card).Border(1, pal.Line).
				Shadow(0, 28, 56, -20, ui.RGBA(30, 14, 4, 0.52)).
				Opacity(op).Translate(0, dy).Scale(sx, sy).
				Role(ui.RoleDialog).Label(pkg.Pname)

			sheet.Children(func() {
				// Grab handle
				ui.Box(c).Width(42).Height(5).Radius(9).Background(pal.Line).AlignSelf(ui.Center)

				// Header row: large icon + title + version/local pills
				ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
					ui.Box(c).Size(58, 58).Shrink(0).Radius(18).
						Background(pal.Bg).Border(1, pal.Line).Center().Clip().Children(func() {
						a.renderPackageIcon(c, pal, pkg, 44)
					})
					ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
						ui.Text(c, pkg.Pname).FontSize(22).FontWeight(800).TextColor(pal.Ink).SingleLine()
						ui.Row(c).Gap(6).Wrap().Children(func() {
							if v := strVal(pkg.Version); v != "" {
								ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Track).Children(func() {
									ui.Text(c, v).Font("monospace").FontSize(11.5).TextColor(pal.Mute)
								})
							}
							if pkg.Local {
								ui.Box(c).Padding(2, 9).Radius(999).Background(pal.LocalWash).Children(func() {
									ui.Text(c, a.t("detail.sourceLocal", nil)).FontSize(11.5).FontWeight(700).TextColor(pal.Local)
								})
							} else {
								ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Soft).Children(func() {
									ui.Text(c, a.t("detail.sourceNixpkgs", nil)).FontSize(11.5).FontWeight(650).TextColor(pal.SoftInk)
								})
							}
						})
					})
				})

				// Full untruncated description
				ui.Text(c, a.describe(pkg)).FontSize(14).LineHeight(1.55).TextColor(pal.Ink).Selectable()

				// Metadata table well
				ui.Column(c).Padding(12, 14).Gap(8).Radius(18).Background(pal.Bg).Border(1, pal.Line).Children(func() {
					metaRow := func(label, val string) {
						if val == "" {
							return
						}
						ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
							ui.Text(c, label).Width(84).Shrink(0).FontSize(12).TextColor(pal.Mute)
							ui.Text(c, val).Font("monospace").FontSize(12).TextColor(pal.Ink).Grow(1).Selectable()
						})
					}
					metaRow(a.t("detail.section", nil), a.t("sections."+pkg.Section, nil))
					metaRow(a.t("detail.module", nil), strVal(pkg.Module))
					metaRow(a.t("detail.license", nil), strings.Join(pkg.License, ", "))
					metaRow(a.t("detail.homepage", nil), strVal(pkg.Homepage))
				})

				// Big tactile action buttons (Pudding tier!)
				ui.Row(c).Gap(10).Children(func() {
					hp := strVal(pkg.Homepage)
					hasHomepage := isSafeHomepageURL(hp)
					if hasHomepage {
						openBtn := focusableButtonRow(c.Key("sheet-open"), pal, a.t("detail.openHomepage", nil)).
							Grow(1).Height(44).Radius(16).
							Background(pal.Caramel).Shadow(0, 10, 20, -10, pal.CarShadow).
							Center().AutoFocus()
						applyPudding(c, openBtn, 0.65)
						openBtn.Children(func() {
							ui.Text(c, a.t("detail.openHomepage", nil)).FontSize(14).FontWeight(750).TextColor(pal.CaramelInk)
						})
						if openBtn.Clicked() {
							a.openURLAndFlash(c, hp)
						}
					}

					copyBtn := focusableButtonRow(c.Key("sheet-copy"), pal, a.t("detail.copyName", nil)).
						Grow(1).Height(44).Radius(16).
						Background(pal.Track).Center()
					if !hasHomepage {
						copyBtn.AutoFocus()
					}
					applyPudding(c, copyBtn, 0.55)
					copyBtn.Children(func() {
						ui.Text(c, a.t("detail.copyName", nil)).FontSize(14).FontWeight(700).TextColor(pal.Ink)
					})
					if copyBtn.Clicked() {
						a.copyAndFlash(c, pkg.Pname)
					}

					closeBtn := focusableButtonRow(c.Key("sheet-close"), pal, a.t("detail.close", nil)).
						Height(44).Padding(0, 18).Radius(16).
						Background(pal.Soft).Center()
					applyPudding(c, closeBtn, 0.55)
					closeBtn.Children(func() {
						ui.Text(c, a.t("detail.close", nil)).FontSize(14).FontWeight(700).TextColor(pal.SoftInk)
					})
					if closeBtn.Clicked() {
						a.closeDetailSheet(c)
					}
				})
			})

			if sheet.PressedOutside() || scrim.OverlayShortcut(0, ui.KeyEscape) {
				a.closeDetailSheet(c)
			}
		})
	})
}

// buildContextMenu renders Caramel Pudding's `cp-menu` context menu growing
// from the pointer's origin on right-click.
func (a *OverviewApp) buildContextMenu(c *ui.Context, pal Palette, winW float32) {
	pkg := *a.menuPkg
	_, winH := c.Size()

	const menuW = float32(196)
	const menuH = float32(168)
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
			row := applyFocusable(ui.Row(c.Key("mi-"+key)), pal).Height(36).Padding(0, 12).Radius(12).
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
				ui.Text(c, label).FontSize(13.5).FontWeight(600).TextColor(pal.Ink)
			})
			if row.Clicked() {
				onClick()
				a.closeContextMenu(c)
			}
		}

		menu.Children(func() {
			item("copy-name", a.t("menu.copyName", nil), func() {
				a.copyAndFlash(c, pkg.Pname)
			})
			if v := strVal(pkg.Version); v != "" {
				item("copy-ver", a.t("menu.copyVersion", nil), func() {
					a.copyAndFlash(c, pkg.Pname+" "+v)
				})
			}
			if hp := strVal(pkg.Homepage); isSafeHomepageURL(hp) {
				item("open-hp", a.t("menu.openHomepage", nil), func() {
					a.openURLAndFlash(c, hp)
				})
			}
			item("shelf", a.t("menu.viewShelf", nil), func() {
				a.viewMode = viewOverview
				a.sectionID = pkg.Section
				a.mainScroll.Y = 0
			})
		})

		if menu.PressedOutside() || menu.OverlayShortcut(0, ui.KeyEscape) {
			a.closeContextMenu(c)
		}
	})
}

// sortedSectionsForTest ensures deterministic inspection in tests.
func (a *OverviewApp) allPackageNames() []string {
	var names []string
	for _, s := range a.snap.Sections {
		for _, p := range s.Items {
			names = append(names, p.Pname)
		}
	}
	sort.Strings(names)
	return names
}

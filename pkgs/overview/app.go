package main

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type activeView string

const (
	viewOverview activeView = "overview"
	viewSettings activeView = "settings"
)

// OverviewApp holds all persistent state of the MyGo native overview app.
type OverviewApp struct {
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

	// Live refresh state
	refreshing   bool
	refreshErr   string
	refreshedAt  time.Time
	snapshotLive bool
	translating  bool

	// Interactive widgets & scroll state
	mainScroll   ui.ScrollState
	sideScroll   ui.ScrollState
	searchHandle ui.Handle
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

	// Optional hooks for tests.
	refreshFunc     func(ctx context.Context) (*Snapshot, error)
	onRefreshDone   func()
	translateFunc   func(ctx context.Context, text string) (string, error)
	onTranslateDone func()
}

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
	return &OverviewApp{
		snap:         snap,
		tr:           tr,
		icons:        newIconCache(),
		repoRoot:     repoRoot,
		appIconSVG:   appSVG,
		locale:       locale,
		themeMode:    prefs.Theme,
		viewMode:     viewOverview,
		refreshedAt:  refreshedAt,
		snapshotLive: live,
		persistPrefs: persist,
		island:       newCaramelIsland(),
		viewCaramel:  newCaramelGroup(999),
		langCaramel:  newCaramelGroup(999),
		shelfCaramel: newCaramelGroup(12),
	}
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
	savePrefs(UserPrefs{Locale: a.locale, Theme: a.themeMode})
}

func (a *OverviewApp) setLocale(code string) {
	if code == a.locale || !a.tr.HasLocale(code) {
		return
	}
	a.locale = code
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

func (a *OverviewApp) copyAndFlash(c *ui.Context, text string) {
	c.WriteClipboard(text)
	preview := text
	if len([]rune(preview)) > 26 {
		preview = string([]rune(preview)[:25]) + "…"
	}
	a.island.Flash(c, a.t("island.copied", map[string]any{"text": preview}), 1800*time.Millisecond, c.Preferences().ReduceMotion)
}

func (a *OverviewApp) openURLAndFlash(c *ui.Context, url string) {
	if url == "" {
		return
	}
	c.OpenURL(url)
	a.island.Flash(c, a.t("island.opened", map[string]any{"text": trimHomepage(url)}), 1800*time.Millisecond, c.Preferences().ReduceMotion)
}

func (a *OverviewApp) triggerRefresh(c *ui.Context, silent bool) {
	if a.refreshing {
		return
	}
	a.refreshing = true
	a.refreshErr = ""
	if !silent && c != nil {
		a.island.Flash(c, a.t("toolbar.refreshing", nil), 30*time.Second, c.Preferences().ReduceMotion)
	}

	fn := a.refreshFunc
	if fn == nil {
		repo := a.repoRoot
		fn = func(ctx context.Context) (*Snapshot, error) {
			return evalFlakeSnapshot(ctx, repo)
		}
	}

	win := a.win
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		snap, err := fn(ctx)
		apply := func() {
			a.refreshing = false
			if err != nil {
				a.refreshErr = err.Error()
				if !silent {
					a.island.SetNotice(a.t("island.refreshFailed", nil), 3*time.Second)
				}
			} else {
				a.snap = snap
				a.refreshedAt = time.Now()
				a.snapshotLive = true
				a.refreshErr = ""
				if !silent {
					a.island.SetNotice(a.t("island.refreshDone", map[string]any{"count": snap.Meta.PackageCount}), 2200*time.Millisecond)
				}
				a.triggerTranslateMissing()
			}
			if a.onRefreshDone != nil {
				a.onRefreshDone()
			}
		}
		if win != nil {
			win.Update(apply)
		} else {
			apply()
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
		return
	}
	a.translating = true

	fn := a.translateFunc
	if fn == nil {
		fn = func(ctx context.Context, text string) (string, error) {
			return translateWithHyMT(ctx, defaultHyMTEndpoint, defaultHyMTModel, text)
		}
	}

	win := a.win
	persist := a.persistPrefs
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()

		changed := false
		sinceRepaint := 0
		for _, pkg := range missing {
			src := strings.TrimSpace(strVal(pkg.Description))
			if src == "" {
				continue
			}
			zh, err := fn(ctx, src)
			if err != nil {
				if isTransportUnavailable(err) {
					break
				}
				continue
			}
			a.tr.SetAutoDescription(locale, pkg.Pname, src, zh)
			changed = true
			sinceRepaint++
			if win != nil && sinceRepaint >= 4 {
				sinceRepaint = 0
				win.Update(func() {})
			}
		}

		if changed && persist {
			_ = saveTranslationCache(translationCachePath(locale), a.tr.SnapshotAutoDescriptions(locale))
		}

		done := func() {
			a.translating = false
			if a.onTranslateDone != nil {
				a.onTranslateDone()
			}
		}
		if win != nil {
			win.Update(done)
		} else {
			done()
		}
	}()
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
	for _, word := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, word) {
			return false
		}
	}
	return true
}

func (a *OverviewApp) filteredSections() ([]Section, int) {
	out := make([]Section, 0, len(a.snap.Sections))
	shown := 0
	for _, sec := range a.snap.Sections {
		if a.sectionID != "" && sec.ID != a.sectionID {
			continue
		}
		items := make([]Package, 0, len(sec.Items))
		for _, pkg := range sec.Items {
			if a.matchesPkg(pkg) {
				items = append(items, pkg)
			}
		}
		if len(items) > 0 {
			out = append(out, Section{ID: sec.ID, Label: sec.Label, Items: items})
			shown += len(items)
		}
	}
	return out, shown
}

func (a *OverviewApp) view(c *ui.Context) {
	// Read desktop dark preference before setting the frame's Caramel theme.
	systemDark := c.Theme().Dark
	isDark := systemDark
	switch a.themeMode {
	case ThemeLight:
		isDark = false
	case ThemeDark:
		isDark = true
	}
	pal := paletteFor(isDark)
	c.SetTheme(buildUITheme(pal))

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
			a.menuPkg = nil
		case a.selectedPkg != nil:
			a.selectedPkg = nil
		case a.island.IsExpanded():
			a.island.Collapse(c)
		case a.query != "":
			a.query = ""
		}
	}

	a.island.Step(c)

	winW, _ := c.Size()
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
	a.buildIslandOverlay(c, pal, winW)
	if a.selectedPkg != nil {
		a.buildDetailSheet(c, pal, winW)
	}
	if a.menuPkg != nil {
		a.buildContextMenu(c, pal, winW)
	}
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

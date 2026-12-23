package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

type shelfItem struct {
	id    string
	label string
	count int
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
		Background(pal.Track).Role(ui.RoleTabList)
	a.viewCaramel.RecordRow(row)
	sheen := ui.RGBA(255, 248, 232, 0.24)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		a.viewCaramel.Paint(p, r, pal.Caramel, sheen, c.Preferences().ReduceMotion)
	})
	row.Children(func() {
		for idx, it := range items {
			mix := a.viewCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.CaramelInk, mix)
			btn := ui.Row(c.Key(string(it.mode))).Grow(1).Height(34).Radius(999).Center().
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(it.label)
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
		Background(pal.Track).Role(ui.RoleTabList).Label(a.t("lang.label", nil))
	a.langCaramel.RecordRow(row)
	sheen := ui.RGBA(255, 250, 240, 0.14)
	row.Draw(func(p *ui.Painter, r ui.Rect) {
		a.langCaramel.Paint(p, r, pal.Soft, sheen, c.Preferences().ReduceMotion)
	})
	row.Children(func() {
		for idx, lang := range langs {
			mix := a.langCaramel.TextMix(c, idx)
			ink := pal.Mute.Mix(pal.SoftInk, mix)
			btn := ui.Row(c.Key("lang-"+lang.Code)).Grow(1).Height(30).Padding(0, 10).Radius(999).Center().
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(lang.Name)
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

func (a *OverviewApp) buildShelfItems() ([]shelfItem, int) {
	shelves := make([]shelfItem, 0, len(a.snap.Sections)+1)
	if a.viewMode == viewSettings {
		allPanels := a.buildSettingsPanels()
		counts := make(map[string]int, len(a.snap.Sections))
		for _, pan := range allPanels {
			counts[pan.Scenario]++
		}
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
	return shelves, activeIdx
}

// buildShelfNavVertical renders the vertical caramel scenario list in the sidebar.
func (a *OverviewApp) buildShelfNavVertical(c *ui.Context, pal Palette) {
	ui.Text(c, a.t("nav.scenarios", nil)).FontSize(10.5).FontWeight(700).
		LetterSpacing(0.8).TextColor(pal.Dim).Padding(6, 10, 0, 10)

	shelves, activeIdx := a.buildShelfItems()
	a.shelfCaramel.Sync(c, activeIdx)

	col := ui.Column(c.Key("shelf-nav-v")).Gap(3)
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

			btn := ui.Row(c.Key("shelf-"+s.id)).Height(34).Padding(0, 10).Radius(12).
				AlignItems(ui.Center).Gap(8).Cursor(ui.CursorPointer).Label(s.label)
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
	shelves, activeIdx := a.buildShelfItems()
	a.shelfCaramel.Sync(c, activeIdx)

	row := ui.Row(c.Key("shelf-nav-h")).Gap(6).Wrap().Role(ui.RoleTabList)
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
			chip := ui.Row(c.Key("hchip-"+s.id)).Height(30).Padding(0, 11).Radius(999).
				AlignItems(ui.Center).Gap(6).Border(1, border).
				Cursor(ui.CursorPointer).Role(ui.RoleTab).Label(s.label)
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
	btn := ui.Row(c).Height(32).Padding(0, 12).Radius(999).Center().
		Background(bg).Border(1, border).Cursor(ui.CursorPointer).Shrink(0).
		Role(ui.RoleButton).Label(label)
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
			if a.viewMode == viewSettings {
				a.buildSettingsContent(c, pal, contentW)
			} else {
				a.buildOverviewContent(c, pal, contentW)
			}
		})
	})
}

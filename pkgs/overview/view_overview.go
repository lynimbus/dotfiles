package main

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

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
	tile := ui.Column(c.Key(key)).Padding(15, 17).Gap(4).Radius(22).
		Background(bg).Border(borderW, borderColor).
		Shadow(0, 10, 22, -12, pal.Shadow).
		Shadow(0, 2, 6, -2, pal.ShadowTight).
		Cursor(ui.CursorPointer).Role(ui.RoleButton).Label(value + " " + label)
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

	card := ui.Row(c.Key("pkg-"+pkg.Pname)).Padding(14).Gap(12).Radius(22).
		Background(pal.Card).Border(1, borderColor).
		Shadow(0, 10, 22, -14, pal.Shadow).
		Shadow(0, 2, 5, -2, pal.ShadowTight).
		AlignItems(ui.Start).Cursor(ui.CursorPointer).
		Role(ui.RoleButton).Label(pkg.Pname)

	if card.Hovered() {
		card.Background(pal.CardHover).Border(1, pal.LineHover)
	}

	// Pudding jelly press & release on package cards!
	applyPudding(c, card, 0.72)

	card.Children(func() {
		iconBox := ui.Box(c).Size(44, 44).Shrink(0).Radius(14).
			Background(pal.Bg).Border(1, pal.Line).Center().Clip()
		iconBox.Children(func() {
			a.renderPackageIcon(c, pal, pkg, 32)
		})
		a.buildPackageCardBody(c, pal, pkg)
	})

	if card.Clicked() {
		pCopy := pkg
		a.selectedPkg = &pCopy
		a.sheetOpenAt = c.Now()
		a.menuPkg = nil
	}
	if card.RightClicked() {
		a.openPackageMenu(c, card, pkg)
	}
}

func (a *OverviewApp) buildPackageCardBody(c *ui.Context, pal Palette, pkg Package) {
	ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Gap(5).Children(func() {
		a.buildPackageCardHeader(c, pal, pkg)
		ui.Text(c, a.describe(pkg)).FontSize(12.5).LineHeight(1.42).TextColor(pal.Mute).MaxLines(2)
		a.buildPackageCardFooter(c, pal, pkg)
	})
}

func (a *OverviewApp) buildPackageCardHeader(c *ui.Context, pal Palette, pkg Package) {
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
}

func (a *OverviewApp) buildPackageCardFooter(c *ui.Context, pal Palette, pkg Package) {
	hp := strVal(pkg.Homepage)
	lic := strings.Join(pkg.License, ", ")
	if hp == "" && lic == "" {
		return
	}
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

func (a *OverviewApp) openPackageMenu(c *ui.Context, card ui.Element, pkg Package) {
	pCopy := pkg
	a.menuPkg = &pCopy
	a.menuOpenAt = c.Now()
	b := card.Bounds()
	if lx, ly, ok := card.PointerPosition(); ok {
		a.menuX = b.X + lx
		a.menuY = b.Y + ly
	} else {
		a.menuX = b.X + b.W*0.5
		a.menuY = b.Y + b.H*0.5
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
			resetBtn := ui.Row(c.Key("reset-filters")).Height(38).Padding(0, 18).Radius(14).
				Background(pal.Caramel).Center().Cursor(ui.CursorPointer).
				Role(ui.RoleButton).Label(a.t("empty.reset", nil))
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

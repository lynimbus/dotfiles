package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
)

// buildIslandOverlay renders the floating top-center CaramelIsland driven by
// three analytical damped springs (real W/H/R — never scaled!).
func (a *OverviewApp) buildIslandOverlay(c *ui.Context, pal Palette, winW float32) {
	pillText, pillRight := a.islandPillLabels()
	a.island.SyncIdleWidth(c, pillText+pillRight)

	w := a.island.Width()
	h := a.island.Height()
	rad := a.island.Radius()
	left := (winW - w) * 0.5
	if left < 10 {
		left = 10
	}

	ui.Overlay(c, func() {
		isl := ui.Box(c.Key("caramel-island")).Absolute().Top(10).Left(left).
			Size(w, h).Radius(rad).Background(pal.IslandBg).
			Shadow(0, 12, 28, -10, ui.RGBA(0, 0, 0, 0.55)).
			Clip().Cursor(ui.CursorPointer).
			Role(ui.RoleButton).Label(a.snap.Meta.Hostname + " status island")

		alpha := a.island.ContentAlpha()
		if !a.island.IsExpanded() {
			a.buildIslandCollapsed(c, pal, isl, alpha, pillText, pillRight, winW)
			return
		}
		a.buildIslandExpanded(c, pal, isl, alpha)
	})
}

func (a *OverviewApp) islandPillLabels() (string, string) {
	if notice := a.island.NoticeText(); notice != "" {
		return notice, ""
	}
	if a.viewMode == viewOverview && (a.query != "" || a.localOnly || a.sectionID != "") {
		_, shown := a.filteredSections()
		return a.snap.Meta.Hostname, a.t("island.filtered", map[string]any{
			"shown": shown,
			"count": a.snap.Meta.PackageCount,
		})
	}
	return a.snap.Meta.Hostname, a.t("island.pkgs", map[string]any{
		"count": a.snap.Meta.PackageCount,
	})
}

func (a *OverviewApp) buildIslandCollapsed(c *ui.Context, pal Palette, isl ui.Element, alpha float32, pillText, pillRight string, winW float32) {
	dotColor := pal.IslandGold
	if a.refreshing {
		dotColor = pal.Local
	}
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
		a.island.Toggle(c, winW)
	}
}

func (a *OverviewApp) buildIslandExpanded(c *ui.Context, pal Palette, isl ui.Element, alpha float32) {
	localRatio := float32(0)
	if a.snap.Meta.PackageCount > 0 {
		localRatio = float32(a.snap.Meta.LocalCount) / float32(a.snap.Meta.PackageCount)
	}
	snapSub := a.t("island.snapshotEmbedded", nil)
	if a.snapshotLive && !a.refreshedAt.IsZero() {
		snapSub = a.t("island.snapshotLive", map[string]any{"time": a.refreshedAt.Format("15:04:05")})
	}

	isl.Children(func() {
		ui.Column(c).Fill().Padding(16, 20).Gap(8).Opacity(alpha).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(10, 10).Radius(5).Background(pal.IslandGold).Shrink(0)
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

			ui.Spacer(c)
			a.buildIslandExpandedActions(c, pal)
		})
	})

	if isl.PressedOutside() || isl.OverlayShortcut(0, ui.KeyEscape) {
		a.island.Collapse(c)
	}
}

func (a *OverviewApp) buildIslandExpandedActions(c *ui.Context, pal Palette) {
	ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
		ref := ui.Row(c.Key("isl-refresh")).Height(32).Padding(0, 14).Radius(999).
			Background(pal.Caramel).Center().Cursor(ui.CursorPointer).
			Role(ui.RoleButton).Label(a.t("island.refreshNow", nil))
		applyTinyFade(ref)
		ref.Children(func() {
			ui.Text(c, a.t("island.refreshNow", nil)).FontSize(12).FontWeight(750).TextColor(pal.CaramelInk)
		})
		if ref.Clicked() {
			a.triggerRefresh(c, false)
		}

		ui.Spacer(c)

		cls := ui.Row(c.Key("isl-close")).Height(32).Padding(0, 12).Radius(999).
			Background(pal.IslandBar).Center().Cursor(ui.CursorPointer).
			Role(ui.RoleButton).Label(a.t("island.close", nil))
		applyTinyFade(cls)
		cls.Children(func() {
			ui.Text(c, a.t("island.close", nil)).FontSize(12).FontWeight(650).TextColor(pal.IslandMute)
		})
		if cls.Clicked() {
			a.island.Collapse(c)
		}
	})
}

// buildDetailSheet renders the Package Detail Sheet with Caramel Pudding's
// `cp-pop` 580ms elastic pop-up entrance.
func (a *OverviewApp) buildDetailSheet(c *ui.Context, pal Palette, winW float32) {
	pkg := *a.selectedPkg
	op, dy, sx, sy := a.detailSheetEntrance(c)
	sheetW := min(float32(520), winW-32)

	ui.Overlay(c, func() {
		scrim := ui.Column(c.Key("detail-scrim")).Absolute().Left(0).Top(0).Right(0).Bottom(0).
			Background(pal.Scrim).Center().Modal()

		scrim.Children(func() {
			a.buildDetailSheetDialog(c, pal, scrim, pkg, sheetW, op, dy, sx, sy)
		})
	})
}

func (a *OverviewApp) detailSheetEntrance(c *ui.Context) (op, dy, sx, sy float32) {
	op, dy, sx, sy = 1, 0, 1, 1
	if c.Preferences().ReduceMotion {
		return op, dy, sx, sy
	}
	const dur = 0.58
	t := float32(c.Now().Sub(a.sheetOpenAt).Seconds() / dur)
	if t < 1 {
		op, dy, sx, sy = evalPopEntrance(t)
		c.Invalidate()
	}
	return op, dy, sx, sy
}

func (a *OverviewApp) buildDetailSheetDialog(c *ui.Context, pal Palette, scrim ui.Element, pkg Package, sheetW, op, dy, sx, sy float32) {
	sheet := ui.Column(c.Key("detail-sheet")).Width(sheetW).Padding(22, 24).Gap(16).
		Radius(28).Background(pal.Card).Border(1, pal.Line).
		Shadow(0, 28, 56, -20, ui.RGBA(30, 14, 4, 0.52)).
		Opacity(op).Translate(0, dy).Scale(sx, sy).
		Role(ui.RoleDialog).Label(pkg.Pname)

	sheet.Children(func() {
		ui.Box(c).Width(42).Height(5).Radius(9).Background(pal.Line).AlignSelf(ui.Center)
		a.buildDetailHeader(c, pal, pkg)
		ui.Text(c, a.describe(pkg)).FontSize(14).LineHeight(1.55).TextColor(pal.Ink).Selectable()
		a.buildDetailMetadata(c, pal, pkg)
		a.buildDetailActions(c, pal, pkg)
	})

	if sheet.PressedOutside() || scrim.OverlayShortcut(0, ui.KeyEscape) {
		a.selectedPkg = nil
	}
}

func (a *OverviewApp) buildDetailHeader(c *ui.Context, pal Palette, pkg Package) {
	ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(58, 58).Shrink(0).Radius(18).
			Background(pal.Bg).Border(1, pal.Line).Center().Clip().Children(func() {
			a.renderPackageIcon(c, pal, pkg, 44)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, pkg.Pname).FontSize(22).FontWeight(800).TextColor(pal.Ink).SingleLine()
			a.buildDetailHeaderPills(c, pal, pkg)
		})
	})
}

func (a *OverviewApp) buildDetailHeaderPills(c *ui.Context, pal Palette, pkg Package) {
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
}

func (a *OverviewApp) buildDetailMetadata(c *ui.Context, pal Palette, pkg Package) {
	ui.Column(c).Padding(12, 14).Gap(8).Radius(18).Background(pal.Bg).Border(1, pal.Line).Children(func() {
		a.buildDetailMetaRow(c, pal, a.t("detail.section", nil), a.t("sections."+pkg.Section, nil))
		a.buildDetailMetaRow(c, pal, a.t("detail.module", nil), strVal(pkg.Module))
		a.buildDetailMetaRow(c, pal, a.t("detail.license", nil), strings.Join(pkg.License, ", "))
		a.buildDetailMetaRow(c, pal, a.t("detail.homepage", nil), strVal(pkg.Homepage))
	})
}

func (a *OverviewApp) buildDetailMetaRow(c *ui.Context, pal Palette, label, val string) {
	if val == "" {
		return
	}
	ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Text(c, label).Width(84).Shrink(0).FontSize(12).TextColor(pal.Mute)
		ui.Text(c, val).Font("monospace").FontSize(12).TextColor(pal.Ink).Grow(1).Selectable()
	})
}

func (a *OverviewApp) buildDetailActions(c *ui.Context, pal Palette, pkg Package) {
	ui.Row(c).Gap(10).Children(func() {
		if hp := strVal(pkg.Homepage); hp != "" {
			a.detailActionButton(c, "sheet-open", a.t("detail.openHomepage", nil), pal.Caramel, pal.CaramelInk, 750, 0.65, true, 0, &pal.CarShadow, func() {
				a.openURLAndFlash(c, hp)
			})
		}
		a.detailActionButton(c, "sheet-copy", a.t("detail.copyName", nil), pal.Track, pal.Ink, 700, 0.55, true, 0, nil, func() {
			a.copyAndFlash(c, pkg.Pname)
		})
		a.detailActionButton(c, "sheet-close", a.t("detail.close", nil), pal.Soft, pal.SoftInk, 700, 0.55, false, 18, nil, func() {
			a.selectedPkg = nil
		})
	})
}

func (a *OverviewApp) detailActionButton(c *ui.Context, key, label string, bg, fg ui.Color, weight int, pudding float32, grow bool, padX float32, shadow *ui.Color, onClick func()) {
	btn := ui.Row(c.Key(key)).Height(44).Radius(16).
		Background(bg).Center().Cursor(ui.CursorPointer).
		Role(ui.RoleButton).Label(label)
	if grow {
		btn.Grow(1)
	}
	if padX > 0 {
		btn.Padding(0, padX)
	}
	if shadow != nil {
		btn.Shadow(0, 10, 20, -10, *shadow)
	}
	applyPudding(c, btn, pudding)
	btn.Children(func() {
		ui.Text(c, label).FontSize(14).FontWeight(weight).TextColor(fg)
	})
	if btn.Clicked() {
		onClick()
	}
}

// buildContextMenu renders Caramel Pudding's `cp-menu` context menu growing
// from the pointer's origin on right-click.
func (a *OverviewApp) buildContextMenu(c *ui.Context, pal Palette, winW float32) {
	pkg := *a.menuPkg
	const menuW = float32(196)
	const menuH = float32(168)
	x, y := a.contextMenuOrigin(c, winW, menuW, menuH)
	op, sx, sy := a.contextMenuEntrance(c)

	ui.Overlay(c, func() {
		menu := ui.Column(c.Key("ctx-menu")).Absolute().Left(x).Top(y).
			Width(menuW).Padding(6).Gap(2).Radius(18).
			Background(pal.Card).Border(1, pal.Line).
			Shadow(0, 20, 42, -16, ui.RGBA(40, 20, 5, 0.48)).
			TransformOrigin(0, 0).Opacity(op).Scale(sx, sy).
			Role(ui.RoleMenu)

		menu.Children(func() {
			a.buildContextMenuItems(c, pal, pkg)
		})

		if menu.PressedOutside() || menu.OverlayShortcut(0, ui.KeyEscape) {
			a.menuPkg = nil
		}
	})
}

func (a *OverviewApp) contextMenuOrigin(c *ui.Context, winW, menuW, menuH float32) (float32, float32) {
	_, winH := c.Size()
	x, y := a.menuX, a.menuY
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
	return x, y
}

func (a *OverviewApp) contextMenuEntrance(c *ui.Context) (op, sx, sy float32) {
	op, sx, sy = 1, 1, 1
	if c.Preferences().ReduceMotion {
		return op, sx, sy
	}
	const dur = 0.60
	t := float32(c.Now().Sub(a.menuOpenAt).Seconds() / dur)
	if t < 1 {
		op, sx, sy = evalMenuEntrance(t)
		c.Invalidate()
	}
	return op, sx, sy
}

func (a *OverviewApp) buildContextMenuItems(c *ui.Context, pal Palette, pkg Package) {
	a.buildContextMenuItem(c, pal, "copy-name", a.t("menu.copyName", nil), func() {
		a.copyAndFlash(c, pkg.Pname)
	})
	if v := strVal(pkg.Version); v != "" {
		a.buildContextMenuItem(c, pal, "copy-ver", a.t("menu.copyVersion", nil), func() {
			a.copyAndFlash(c, pkg.Pname+" "+v)
		})
	}
	if hp := strVal(pkg.Homepage); hp != "" {
		a.buildContextMenuItem(c, pal, "open-hp", a.t("menu.openHomepage", nil), func() {
			a.openURLAndFlash(c, hp)
		})
	}
	a.buildContextMenuItem(c, pal, "shelf", a.t("menu.viewShelf", nil), func() {
		a.viewMode = viewOverview
		a.sectionID = pkg.Section
		a.mainScroll.Y = 0
	})
}

func (a *OverviewApp) buildContextMenuItem(c *ui.Context, pal Palette, key, label string, onClick func()) {
	row := ui.Row(c.Key("mi-"+key)).Height(36).Padding(0, 12).Radius(12).
		AlignItems(ui.Center).Cursor(ui.CursorPointer).Role(ui.RoleMenuItem).Label(label)
	if row.Hovered() {
		row.Background(pal.Soft)
	}
	applyTinyFade(row)
	row.Children(func() {
		ui.Text(c, label).FontSize(13.5).FontWeight(600).TextColor(pal.Ink)
	})
	if row.Clicked() {
		onClick()
		a.menuPkg = nil
	}
}

package main

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/ui"
)

type settingRow struct {
	Key   string
	Value any
}

type codeValue struct {
	Code string
}

type settingPanel struct {
	Scenario string
	Key      string
	Rows     []settingRow
}

type scenarioGroup struct {
	id     string
	panels []settingPanel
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

func (a *OverviewApp) settingRowMatches(r settingRow) bool {
	q := strings.TrimSpace(a.query)
	if q == "" {
		return true
	}
	var raw string
	switch x := r.Value.(type) {
	case codeValue:
		raw = x.Code
	case []string:
		raw = strings.Join(x, " ")
	case string:
		raw = x
	default:
		b, _ := json.Marshal(x)
		raw = string(b)
	}
	hay := strings.ToLower(a.ts(r.Key) + " " + r.Key + " " + raw)
	for _, w := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

func (a *OverviewApp) filteredSettingsPanels() []settingPanel {
	all := a.buildSettingsPanels()
	words := strings.Fields(strings.ToLower(strings.TrimSpace(a.query)))
	var out []settingPanel
	for _, pan := range all {
		if a.sectionID != "" && pan.Scenario != a.sectionID {
			continue
		}
		nonEmpty := make([]settingRow, 0, len(pan.Rows))
		for _, r := range pan.Rows {
			if !isEmptySettingValue(r.Value) {
				nonEmpty = append(nonEmpty, r)
			}
		}
		if len(nonEmpty) == 0 {
			continue
		}
		title := a.ts(pan.Key)
		tag := a.ts(pan.Key + ".tag")
		scenarioLabel := a.t("sections."+pan.Scenario, nil)
		headHay := strings.ToLower(title + " " + tag + " " + pan.Scenario + " " + scenarioLabel)
		headHit := len(words) > 0
		for _, w := range words {
			if !strings.Contains(headHay, w) {
				headHit = false
				break
			}
		}
		var kept []settingRow
		if headHit || len(words) == 0 {
			kept = nonEmpty
		} else {
			for _, r := range nonEmpty {
				if a.settingRowMatches(r) {
					kept = append(kept, r)
				}
			}
		}
		if len(kept) > 0 {
			out = append(out, settingPanel{Scenario: pan.Scenario, Key: pan.Key, Rows: kept})
		}
	}
	return out
}

func groupSettingsByScenario(panels []settingPanel) []scenarioGroup {
	var groups []scenarioGroup
	for _, pan := range panels {
		if len(groups) == 0 || groups[len(groups)-1].id != pan.Scenario {
			groups = append(groups, scenarioGroup{id: pan.Scenario, panels: []settingPanel{pan}})
		} else {
			groups[len(groups)-1].panels = append(groups[len(groups)-1].panels, pan)
		}
	}
	return groups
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

	for _, grp := range groupSettingsByScenario(panels) {
		a.buildSettingsGroup(c, pal, grp, narrowRows)
	}

	ui.Box(c).Padding(16, 0, 0, 0).BorderWidth(1, 0, 0, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, a.t("foot.settings", nil)).Font("monospace").FontSize(11.5).TextColor(pal.Dim)
	})
}

func (a *OverviewApp) buildSettingsGroup(c *ui.Context, pal Palette, grp scenarioGroup, narrowRows bool) {
	ui.Column(c.Key("set-grp-" + grp.id)).Gap(12).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			ui.Text(c, a.t("sections."+grp.id, nil)).FontSize(17).FontWeight(750).TextColor(pal.Ink)
			ui.Box(c).Padding(2, 9).Radius(999).Background(pal.Track).Children(func() {
				ui.Text(c, "modules/"+grp.id).Font("monospace").FontSize(11).FontWeight(650).TextColor(pal.Mute)
			})
		})
		for _, pan := range grp.panels {
			a.buildSettingsPanel(c, pal, pan, narrowRows)
		}
	})
}

func (a *OverviewApp) buildSettingsPanel(c *ui.Context, pal Palette, pan settingPanel, narrowRows bool) {
	title := a.ts(pan.Key)
	tag := a.ts(pan.Key + ".tag")

	ui.Column(c.Key("panel-"+pan.Key)).Radius(22).
		Background(pal.Card).Border(1, pal.Line).
		Shadow(0, 10, 22, -14, pal.Shadow).Clip().
		Children(func() {
			ui.Row(c).Padding(13, 18).Gap(10).AlignItems(ui.Center).
				BorderWidth(0, 0, 1, 0).BorderColor(pal.Line).Children(func() {
				ui.Box(c).Size(8, 8).Radius(4).Background(pal.Local).Shrink(0)
				ui.Text(c, title).FontSize(15).FontWeight(750).TextColor(pal.Ink)
				ui.Spacer(c)
				ui.Box(c).Padding(2, 9).Radius(8).Background(pal.Track).Children(func() {
					ui.Text(c, tag).Font("monospace").FontSize(11).TextColor(pal.Mute)
				})
			})
			for i, r := range pan.Rows {
				a.buildSettingsRow(c, pal, r, i == len(pan.Rows)-1, narrowRows)
			}
		})
}

func (a *OverviewApp) buildSettingsRow(c *ui.Context, pal Palette, r settingRow, isLast, narrowRows bool) {
	var bw float32 = 1
	if isLast {
		bw = 0
	}
	if narrowRows {
		ui.Column(c.Key(r.Key)).Padding(10, 18).Gap(4).
			BorderWidth(0, 0, bw, 0).BorderColor(pal.Line).Children(func() {
			ui.Text(c, a.ts(r.Key)).Font("monospace").FontSize(12).TextColor(pal.Mute)
			a.renderSettingValue(c, pal, r.Key, r.Value)
		})
		return
	}
	ui.Row(c.Key(r.Key)).Padding(10, 18).Gap(16).AlignItems(ui.Start).
		BorderWidth(0, 0, bw, 0).BorderColor(pal.Line).Children(func() {
		ui.Text(c, a.ts(r.Key)).Width(210).Shrink(0).
			Font("monospace").FontSize(12.5).TextColor(pal.Mute)
		ui.Column(c).Grow(1).Shrink(1).MinWidth(0).Children(func() {
			a.renderSettingValue(c, pal, r.Key, r.Value)
		})
	})
}

func (a *OverviewApp) renderSettingValue(c *ui.Context, pal Palette, key string, val any) {
	switch x := val.(type) {
	case codeValue:
		a.renderCodeSettingValue(c, pal, key, x.Code)

	case bool:
		color := pal.Dim
		label := a.t("value.off", nil)
		if x {
			color = pal.Local
			label = a.t("value.on", nil)
		}
		ui.Text(c, label).FontSize(13).FontWeight(700).TextColor(color)

	case []string:
		a.renderInlineTags(c, pal, x)

	case []any:
		strs := make([]string, 0, len(x))
		for _, item := range x {
			strs = append(strs, formatAnyCompact(item))
		}
		a.renderInlineTags(c, pal, strs)

	case map[string]string:
		keys := sortedMapKeys(x)
		pairs := make([]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, k+"="+x[k])
		}
		a.renderInlineTags(c, pal, pairs)

	case map[string]any:
		keys := sortedMapKeys(x)
		pairs := make([]string, 0, len(keys))
		for _, k := range keys {
			pairs = append(pairs, k+"="+formatAnyCompact(x[k]))
		}
		a.renderInlineTags(c, pal, pairs)

	default:
		raw := fmt.Sprint(x)
		pretty := prettyPath(raw)
		btn := ui.Box(c).Cursor(ui.CursorPointer)
		applyTinyFade(btn)
		btn.Children(func() {
			ui.Text(c, pretty).Font("monospace").FontSize(12.5).TextColor(pal.Ink)
		})
		if btn.Clicked() {
			a.copyAndFlash(c, raw)
		}
	}
}

func (a *OverviewApp) renderCodeSettingValue(c *ui.Context, pal Palette, key, rawCode string) {
	body, lineCount := dedentCode(rawCode)
	linesLabel := a.t("card.lines", map[string]any{"n": lineCount})
	marker := "▸ "
	if a.fishCodeOpen {
		marker = "▾ "
	}

	// Collapsible script block: intentionally NOT pudding-animated (Pitfall #9).
	ui.Column(c).Gap(8).Children(func() {
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			toggle := ui.Row(c.Key("toggle-"+key)).Padding(4, 10).Radius(10).
				Background(pal.Soft).Cursor(ui.CursorPointer).Role(ui.RoleButton).
				Label(linesLabel)
			applyTinyFade(toggle)
			toggle.Children(func() {
				ui.Text(c, marker+linesLabel).FontSize(12).FontWeight(650).TextColor(pal.SoftInk)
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

func (a *OverviewApp) renderInlineTags(c *ui.Context, pal Palette, rawItems []string) {
	ui.Row(c).Gap(6).Wrap().Children(func() {
		for idx, raw := range rawItems {
			pretty := prettyPath(raw)
			tag := ui.Box(c.Key(fmt.Sprintf("tag-%d", idx))).Padding(3, 9).Radius(9).
				Background(pal.Bg).Border(1, pal.Line).Cursor(ui.CursorPointer)
			if tag.Hovered() {
				tag.Border(1, pal.LineHover)
			}
			applyTinyFade(tag)
			tag.Children(func() {
				ui.Text(c, pretty).Font("monospace").FontSize(11.5).TextColor(pal.Ink)
			})
			if tag.Clicked() {
				a.copyAndFlash(c, raw)
			}
		}
	})
}

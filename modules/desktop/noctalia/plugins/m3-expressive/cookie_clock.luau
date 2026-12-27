--!nonstrict
-- Editorial Chronometer Plate (FIG. 01 // CHRONO).
-- Pairs a concentric orbital date medallion (echoing the geometric halos in both
-- wallpapers) with Liberation Serif time typography and tracked monospace indexing.

local theme = require("./theme")

local lastKey = ""

local function dateMedallion(dayText: string, monShort: string)
  return ui.row({
    width = 72,
    height = 72,
    radius = 999,
    fill = theme.tokens.medallionFill,
    border = theme.tokens.accentPrimary,
    borderWidth = 1.5,
    align = "center",
    justify = "center",
  }, {
    ui.column({
      width = 54,
      height = 54,
      radius = 999,
      border = theme.tokens.subtleBorder,
      borderWidth = 1,
      align = "center",
      justify = "center",
      gap = 0,
    }, {
      ui.label({
        text = dayText,
        fontFamily = theme.fonts.serif,
        fontSize = 20,
        fontWeight = "bold",
        color = theme.tokens.accentPrimary,
      }),
      ui.label({
        text = monShort,
        fontFamily = theme.fonts.mono,
        fontSize = 8.5,
        fontWeight = "medium",
        color = theme.tokens.textSecondary,
      }),
    }),
  })
end

local function clockPanel(timeText: string, dateLine: string, tzTag: string)
  return ui.column({ flexGrow = 1, height = 84, justify = "space_between", align = "stretch" }, {
    theme.headerRow("FIG. 01", "// CHRONO", tzTag, { titleGap = 5 }),
    theme.divider(),
    ui.label({
      text = timeText,
      fontFamily = theme.fonts.serif,
      fontSize = 38,
      fontWeight = "bold",
      color = theme.tokens.textPrimary,
    }),
    ui.label({
      text = dateLine,
      fontFamily = theme.fonts.mono,
      fontSize = 9.5,
      fontWeight = "medium",
      color = theme.tokens.accentSecondary,
    }),
  })
end

local function render()
  local now = os.time()
  local t = os.date("*t", now)
  local timeText = string.format("%02d:%02d", t.hour, t.min)
  local dateLine = string.upper(os.date("%a · %d %b %Y", now))
  local tzTag = os.date("%Z", now)
  local dayText = string.format("%02d", t.day)
  local monShort = string.upper(os.date("%b", now))

  local key = timeText .. "|" .. dateLine .. "|" .. tzTag
  if key == lastKey then
    return
  end
  lastKey = key

  desktopWidget.render(theme.cardShell({
    layout = "row",
    width = 316,
    height = 106,
    paddingH = 14,
    paddingV = 11,
    gap = 14,
    align = "center",
  }, {
    dateMedallion(dayText, monShort),
    -- Vertical hairline divider
    theme.divider(1, 76),
    clockPanel(timeText, dateLine, tzTag),
  }))
end

function update()
  noctalia.setUpdateInterval(5000)
  render()
end

render()

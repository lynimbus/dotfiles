--!nonstrict
-- Editorial Ephemeris Plate (FIG. 02 // EPHEMERIS).
-- Matches FIG. 01, FIG. 03, and FIG. 04 exact geometry, hairline rules, and palette roles.

local theme = require("./theme")

local SECONDS_PER_DAY = 86400
local WEEKDAYS = { "MO", "TU", "WE", "TH", "FR", "SA", "SU" }
local lastKey = ""

local function dayCell(day: number, isToday: boolean, inMonth: boolean)
  local textColor = if isToday
    then theme.tokens.onAccentPrimary
    elseif inMonth then theme.tokens.textPrimary
    else theme.tokens.textSecondary
  local fontWeight = if isToday then "bold" elseif inMonth then "medium" else "normal"
  local isOutOfMonth = not isToday and not inMonth

  return ui.row({
    width = 30,
    height = 28,
    radius = 4,
    fill = if isToday then theme.tokens.accentPrimary else nil,
    border = if isOutOfMonth then theme.tokens.subtleBorder else nil,
    borderWidth = if isOutOfMonth then 1 else nil,
    align = "center",
    justify = "center",
  }, {
    ui.label({
      text = string.format("%02d", day),
      fontFamily = theme.fonts.serif,
      fontSize = 15,
      fontWeight = fontWeight,
      color = textColor,
    }),
  })
end

local function buildWeekColumns(today: any, mondayTime: number)
  local dayCols = {}
  for i = 0, 6 do
    local d = os.date("*t", mondayTime + i * SECONDS_PER_DAY)
    local isToday = (d.day == today.day and d.month == today.month and d.year == today.year)
    local inMonth = (d.month == today.month)

    table.insert(
      dayCols,
      ui.column({ key = "d" .. tostring(i), width = 38, align = "center", gap = 5 }, {
        ui.label({
          text = WEEKDAYS[i + 1],
          fontFamily = theme.fonts.mono,
          fontSize = 9.5,
          fontWeight = if isToday then "bold" else "medium",
          color = if isToday then theme.tokens.accentPrimary else theme.tokens.textSecondary,
        }),
        dayCell(d.day, isToday, inMonth),
      })
    )
  end
  return dayCols
end

local function render()
  local now = os.time()
  local today = os.date("*t", now)
  local dayKey = string.format("%04d-%02d-%02d", today.year, today.month, today.day)
  if dayKey == lastKey then
    return
  end
  lastKey = dayKey

  -- Lua os.date wday: 1 = Sun, 2 = Mon, ..., 7 = Sat -> convert to 0 = Mon .. 6 = Sun
  local mondayOffset = (today.wday + 5) % 7
  local noonToday = os.time({
    year = today.year,
    month = today.month,
    day = today.day,
    hour = 12,
    min = 0,
    sec = 0,
  })
  local mondayTime = noonToday - mondayOffset * SECONDS_PER_DAY
  local dayCols = buildWeekColumns(today, mondayTime)

  local monthLabel = string.upper(os.date("%B %Y", now))
  local thursday = os.date("*t", mondayTime + 3 * SECONDS_PER_DAY)
  local weekNum = math.floor((thursday.yday - 1) / 7) + 1
  local weekLabel = string.format("WK %02d", weekNum)

  desktopWidget.render(theme.cardShell({
    width = 316,
    height = 106,
    paddingH = 14,
    paddingV = 11,
    gap = 7,
    justify = "space_between",
  }, {
    theme.headerRow("FIG. 02", "// " .. monthLabel, weekLabel, {
      titleColor = theme.tokens.textPrimary,
    }),
    theme.divider(),
    ui.row({ justify = "space_between", align = "center" }, dayCols),
  }))
end

function update()
  noctalia.setUpdateInterval(60000)
  render()
end

render()

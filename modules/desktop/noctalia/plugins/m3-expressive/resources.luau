--!nonstrict
-- Editorial Telemetry Plate (FIG. 03 // TELEMETRY).
-- Directly echoes the FIG. 03 spectrum bar charts in both wallpapers.

local theme = require("./theme")

local HISTORY_LEN = 10
local BAR_MAX_HEIGHT = 22

local cpuHist: { number } = {}
local ramHist: { number } = {}
for i = 1, HISTORY_LEN do
  cpuHist[i] = 0
  ramHist[i] = 0
end

local function pushSample(buf: { number }, val: number)
  for i = 1, HISTORY_LEN - 1 do
    buf[i] = buf[i + 1]
  end
  buf[HISTORY_LEN] = math.max(0, math.min(100, val))
end

local function meterContainer(bars: { any }, baselineFill: string)
  return ui.column({ gap = 0 }, {
    ui.row({ height = BAR_MAX_HEIGHT, gap = 3, align = "end" }, bars),
    ui.row({ height = 1, fill = baselineFill }, {}),
  })
end

local function spectrumBars(keyPrefix: string, values: { number }, role: string)
  local bars = {}
  local count = #values
  local historySpan = math.max(1, count - 1)
  local alphaRange = theme.tokens.spectrumHistoryMaxAlpha - theme.tokens.spectrumMinAlpha
  for i = 1, count do
    local pct = values[i]
    local bh = math.max(2, math.floor((pct / 100.0) * BAR_MAX_HEIGHT + 0.5))
    local alpha = if i == count
      then theme.tokens.spectrumLatestAlpha
      else theme.tokens.spectrumMinAlpha + alphaRange * ((i - 1) / historySpan)
    local fill = if alpha >= 1.0 then role else string.format("%s/%.2f", role, alpha)
    table.insert(
      bars,
      ui.row({
        key = keyPrefix .. tostring(i),
        width = 4,
        height = bh,
        radius = 1,
        fill = fill,
      }, {})
    )
  end

  return meterContainer(bars, theme.tokens.meterBaseline)
end

local function diskMeter(diskPct: number?, role: string)
  local bars = {}
  local count = HISTORY_LEN
  local filledCount = if diskPct ~= nil
    then math.max(0, math.min(count, math.floor((diskPct / 100.0) * count + 0.5)))
    else 0
  for i = 1, count do
    local filled = (i <= filledCount)
    local bh = if filled then math.floor(5 + (i / count) * (BAR_MAX_HEIGHT - 5) + 0.5) else 3
    table.insert(
      bars,
      ui.row({
        key = "diskb" .. tostring(i),
        width = 4,
        height = bh,
        radius = 1,
        fill = if filled then role else theme.tokens.meterUnfilled,
      }, {})
    )
  end

  return meterContainer(bars, theme.tokens.meterBaseline)
end

local function metricColumn(key: string, title: string, pct: number?, role: string, meterNode: any)
  local valueChildren: { any } = {
    ui.label({
      text = if pct ~= nil then tostring(pct) else "--",
      fontFamily = theme.fonts.serif,
      fontSize = 22,
      fontWeight = "bold",
      color = if pct ~= nil then theme.tokens.textPrimary else theme.tokens.textSecondary,
    }),
  }
  if pct ~= nil then
    table.insert(
      valueChildren,
      ui.label({
        text = "%",
        fontFamily = theme.fonts.serif,
        fontSize = 12,
        fontWeight = "medium",
        color = theme.tokens.textSecondary,
      })
    )
  end

  return ui.column({ key = key, flexGrow = 1, gap = 2, align = "start" }, {
    ui.label({
      text = title,
      fontFamily = theme.fonts.mono,
      fontSize = 9.5,
      fontWeight = "bold",
      color = role,
    }),
    ui.row({ align = "end", gap = 1 }, valueChildren),
    meterNode,
  })
end

local function statusBadge(statusLabel: string, statusColor: string)
  return ui.row({ gap = 5, align = "center" }, {
    ui.row({
      width = 5,
      height = 5,
      radius = 999,
      fill = statusColor,
    }, {}),
    ui.label({
      text = statusLabel,
      fontFamily = theme.fonts.mono,
      fontSize = 9,
      fontWeight = "medium",
      color = theme.tokens.textSecondary,
    }),
  })
end

local function columnDivider()
  return theme.divider(1, 64)
end

local function readPercent(tbl: any): number?
  if type(tbl) == "table" and type(tbl.usagePercent) == "number" and tbl.usagePercent == tbl.usagePercent then
    return math.floor(math.max(0, math.min(100, tbl.usagePercent)) + 0.5)
  end
  return nil
end

local function render()
  local stats = noctalia.systemStats()
  local cpuPct: number? = if type(stats) == "table" then readPercent(stats.cpu) else nil
  local ramPct: number? = if type(stats) == "table" then readPercent(stats.ram) else nil

  local disk = noctalia.diskStats("/")
  local diskPct: number? = readPercent(disk)

  if cpuPct ~= nil then
    pushSample(cpuHist, cpuPct)
  end
  if ramPct ~= nil then
    pushSample(ramHist, ramPct)
  end

  local availableCount = (if cpuPct ~= nil then 1 else 0)
    + (if ramPct ~= nil then 1 else 0)
    + (if diskPct ~= nil then 1 else 0)

  local statusLabel = "OFFLINE"
  local statusColor = theme.tokens.meterUnfilled
  if availableCount == 3 then
    statusLabel = "LIVE"
    statusColor = theme.tokens.accentPrimary
  elseif availableCount > 0 then
    statusLabel = "PARTIAL"
    statusColor = theme.tokens.accentTertiary
  end

  desktopWidget.render(theme.cardShell({
    width = 316,
    height = 116,
    paddingH = 14,
    paddingV = 10,
    gap = 6,
    justify = "space_between",
  }, {
    theme.headerRow("FIG. 03", "// TELEMETRY", statusBadge(statusLabel, statusColor)),
    theme.divider(),
    -- Three synchronized telemetry columns
    ui.row({ gap = 10, align = "end" }, {
      metricColumn(
        "cpu",
        "CPU",
        cpuPct,
        theme.tokens.accentPrimary,
        spectrumBars("cpub", cpuHist, theme.tokens.accentPrimary)
      ),
      columnDivider(),
      metricColumn(
        "ram",
        "RAM",
        ramPct,
        theme.tokens.accentSecondary,
        spectrumBars("ramb", ramHist, theme.tokens.accentSecondary)
      ),
      columnDivider(),
      metricColumn(
        "disk",
        "DISK",
        diskPct,
        theme.tokens.accentTertiary,
        diskMeter(diskPct, theme.tokens.accentTertiary)
      ),
    }),
  }))
end

function update()
  noctalia.setUpdateInterval(2000)
  render()
end

render()

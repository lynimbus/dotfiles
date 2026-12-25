--!nonstrict
-- Editorial Telemetry Plate (FIG. 03 // TELEMETRY).
-- Directly echoes the FIG. 03 spectrum bar charts in both wallpapers.

local MONO_FONT = "JetBrainsMono NF"
local SERIF_FONT = "Liberation Serif"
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
  for i = 1, count do
    local pct = values[i]
    local bh = math.max(2, math.floor((pct / 100.0) * BAR_MAX_HEIGHT + 0.5))
    local alpha = if i == count then 0.95 else (0.45 + 0.35 * (i / count))
    table.insert(
      bars,
      ui.row({
        key = keyPrefix .. tostring(i),
        width = 4,
        height = bh,
        radius = 1,
        fill = string.format("%s/%.2f", role, alpha),
      }, {})
    )
  end

  return meterContainer(bars, role .. "/0.35")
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
        fill = if filled then (role .. "/0.88") else "outline_variant/0.38",
      }, {})
    )
  end

  return meterContainer(bars, "outline_variant/0.40")
end

local function metricColumn(key: string, title: string, pct: number?, role: string, meterNode: any)
  local valueChildren: { any } = {
    ui.label({
      text = if pct ~= nil then tostring(pct) else "--",
      fontFamily = SERIF_FONT,
      fontSize = 22,
      fontWeight = "bold",
      color = if pct ~= nil then "on_surface" else "on_surface_variant/0.65",
    }),
  }
  if pct ~= nil then
    table.insert(
      valueChildren,
      ui.label({
        text = "%",
        fontFamily = SERIF_FONT,
        fontSize = 12,
        fontWeight = "medium",
        color = "on_surface_variant/0.82",
      })
    )
  end

  return ui.column({ key = key, flexGrow = 1, gap = 2, align = "start" }, {
    ui.label({
      text = title,
      fontFamily = MONO_FONT,
      fontSize = 9.5,
      fontWeight = "bold",
      color = role,
    }),
    ui.row({ align = "end", gap = 1 }, valueChildren),
    meterNode,
  })
end

local function headerRow(statusLabel: string, statusColor: string)
  return ui.row({ justify = "space_between", align = "center" }, {
    ui.row({ gap = 6, align = "center" }, {
      ui.label({
        text = "FIG. 03",
        fontFamily = MONO_FONT,
        fontSize = 9.5,
        fontWeight = "bold",
        color = "primary",
      }),
      ui.label({
        text = "// TELEMETRY",
        fontFamily = MONO_FONT,
        fontSize = 9.5,
        fontWeight = "medium",
        color = "on_surface_variant/0.82",
      }),
    }),
    ui.row({ gap = 5, align = "center" }, {
      ui.row({
        width = 5,
        height = 5,
        radius = 999,
        fill = statusColor,
      }, {}),
      ui.label({
        text = statusLabel,
        fontFamily = MONO_FONT,
        fontSize = 9,
        fontWeight = "medium",
        color = "on_surface_variant/0.72",
      }),
    }),
  })
end

local function columnDivider()
  return ui.row({ width = 1, height = 64, fill = "outline_variant/0.28" }, {})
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
  local statusColor = "outline_variant/0.65"
  if availableCount == 3 then
    statusLabel = "LIVE"
    statusColor = "primary"
  elseif availableCount > 0 then
    statusLabel = "PARTIAL"
    statusColor = "tertiary"
  end

  desktopWidget.render(ui.column({
    width = 316,
    height = 116,
    paddingH = 14,
    paddingV = 10,
    gap = 6,
    radius = 6,
    fill = "surface/0.86",
    border = "outline_variant/0.58",
    borderWidth = 1,
    justify = "space_between",
  }, {
    headerRow(statusLabel, statusColor),
    ui.row({
      height = 1,
      fill = "outline_variant/0.38",
    }, {}),
    -- Three synchronized telemetry columns
    ui.row({ gap = 10, align = "end" }, {
      metricColumn("cpu", "CPU", cpuPct, "primary", spectrumBars("cpub", cpuHist, "primary")),
      columnDivider(),
      metricColumn("ram", "RAM", ramPct, "secondary", spectrumBars("ramb", ramHist, "secondary")),
      columnDivider(),
      metricColumn("disk", "DISK", diskPct, "tertiary", diskMeter(diskPct, "tertiary")),
    }),
  }))
end

function update()
  noctalia.setUpdateInterval(2000)
  render()
end

render()

--!nonstrict
-- Editorial Session Plate (FIG. 04 // SESSION).
-- Combines a concentric orbital monogram badge, serif greeting + host uptime,
-- and crisp micro-radius action controls (Lock, Settings, Session).

local theme = require("./theme")

local SECONDS_PER_DAY = 86400
local SECONDS_PER_HOUR = 3600
local SECONDS_PER_MINUTE = 60
local lastKey = ""

local username = noctalia.getenv("USER") or "user"
local initial = string.upper(string.sub(username, 1, 1))
local hostname = "nixos"
do
  local rawHost = noctalia.readFile("/etc/hostname")
  if rawHost and rawHost ~= "" then
    hostname = noctalia.string.trim(rawHost)
  end
end

local function readUptime(): string
  local raw = noctalia.readFile("/proc/uptime")
  if not raw then
    return ""
  end
  local secs = tonumber(string.match(raw, "^(%d+)"))
  if not secs then
    return ""
  end
  local days = math.floor(secs / SECONDS_PER_DAY)
  local hours = math.floor((secs % SECONDS_PER_DAY) / SECONDS_PER_HOUR)
  local mins = math.floor((secs % SECONDS_PER_HOUR) / SECONDS_PER_MINUTE)
  if days > 0 then
    return string.format("UP %dD %dH", days, hours)
  elseif hours > 0 then
    return string.format("UP %dH %02dM", hours, mins)
  else
    return string.format("UP %dM", mins)
  end
end

local function greetingForHour(hour: number): string
  if hour < 6 then
    return "Good Night"
  elseif hour < 12 then
    return "Good Morning"
  elseif hour < 18 then
    return "Good Afternoon"
  else
    return "Good Evening"
  end
end

local function identityRow(greeting: string)
  return ui.row({ gap = 10, align = "center" }, {
    ui.row({
      width = 36,
      height = 36,
      radius = 999,
      fill = theme.tokens.badgeFill,
      border = theme.tokens.accentPrimary,
      borderWidth = 1.2,
      align = "center",
      justify = "center",
    }, {
      ui.row({
        width = 28,
        height = 28,
        radius = 999,
        border = theme.tokens.subtleBorder,
        borderWidth = 1,
        align = "center",
        justify = "center",
      }, {
        ui.label({
          text = initial,
          fontFamily = theme.fonts.serif,
          fontSize = 15,
          fontWeight = "bold",
          color = theme.tokens.textPrimary,
        }),
      }),
    }),
    ui.column({ gap = 1, flexGrow = 1, align = "start" }, {
      ui.label({
        text = string.format("%s, %s", greeting, username),
        fontFamily = theme.fonts.serif,
        fontSize = 15,
        fontWeight = "bold",
        color = theme.tokens.textPrimary,
      }),
      ui.label({
        text = string.format("%s@%s", username, hostname),
        fontFamily = theme.fonts.mono,
        fontSize = 10,
        fontWeight = "medium",
        color = theme.tokens.textSecondary,
      }),
    }),
  })
end

local function actionStrip()
  return ui.row({ gap = 6, align = "center" }, {
    theme.labeledActionButton({
      key = "lock",
      label = "LOCK",
      glyphName = "lock",
      fill = theme.tokens.accentPrimary,
      border = theme.tokens.buttonBorder,
      glyphColor = theme.tokens.onAccentPrimary,
      labelColor = theme.tokens.onAccentPrimary,
      flexGrow = 0.85,
      command = { "noctalia", "msg", "session", "lock" },
    }),
    theme.labeledActionButton({
      key = "settings",
      label = "SETTINGS",
      glyphName = "settings",
      glyphColor = theme.tokens.textPrimary,
      labelColor = theme.tokens.textPrimary,
      flexGrow = 1.15,
      command = { "noctalia", "msg", "settings-toggle" },
    }),
    theme.labeledActionButton({
      key = "session",
      label = "SESSION",
      glyphName = "power",
      glyphColor = theme.tokens.accentTertiary,
      labelColor = theme.tokens.textPrimary,
      flexGrow = 1.0,
      command = { "noctalia", "msg", "panel-toggle", "session" },
    }),
  })
end

local function render()
  local now = os.date("*t")
  local up = readUptime()
  local greeting = greetingForHour(now.hour)
  local key = up .. "|" .. greeting
  if key == lastKey then
    return
  end
  lastKey = key

  desktopWidget.render(theme.cardShell({
    width = 316,
    height = 116,
    paddingH = 14,
    paddingV = 10,
    gap = 7,
    justify = "space_between",
  }, {
    theme.headerRow("FIG. 04", "// SESSION", up),
    theme.divider(),
    identityRow(greeting),
    actionStrip(),
  }))
end

function update()
  noctalia.setUpdateInterval(30000)
  render()
end

render()

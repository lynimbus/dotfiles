--!nonstrict
-- Shared accessible palette tokens and UI primitives for lynimbus/m3-expressive.
-- Keeps card surfaces, text, borders, telemetry meters, and labeled action controls
-- above WCAG 2.2 AA contrast minimums across dark and light m3-tonal-spot palettes.

local theme = {}

theme.fonts = {
  mono = "JetBrainsMono NF",
  serif = "Liberation Serif",
}

theme.tokens = {
  cardFill = "surface/0.96",
  cardBorder = "outline",
  divider = "outline_variant",
  subtleBorder = "outline_variant",
  medallionFill = "surface_container_high",
  badgeFill = "surface_container_high",
  buttonFill = "surface_container_high",
  buttonBorder = "outline",
  textPrimary = "on_surface",
  textSecondary = "on_surface_variant",
  accentPrimary = "primary",
  onAccentPrimary = "on_primary",
  accentSecondary = "secondary",
  accentTertiary = "tertiary",
  meterUnfilled = "outline",
  meterBaseline = "outline",
  spectrumMinAlpha = 0.80,
  spectrumHistoryMaxAlpha = 0.94,
  spectrumLatestAlpha = 1.00,
}

function theme.cardShell(
  opts: {
    layout: string?,
    width: number?,
    height: number?,
    paddingH: number?,
    paddingV: number?,
    gap: number?,
    align: string?,
    justify: string?,
  },
  children: { any }
)
  local container = if opts.layout == "row" then ui.row else ui.column
  local props: { [string]: any } = {
    width = opts.width or 316,
    height = opts.height or 116,
    paddingH = opts.paddingH or 14,
    paddingV = opts.paddingV or 10,
    gap = opts.gap or 7,
    radius = 6,
    fill = theme.tokens.cardFill,
    border = theme.tokens.cardBorder,
    borderWidth = 1,
  }
  if opts.align then
    props.align = opts.align
  end
  if opts.justify then
    props.justify = opts.justify
  end
  return container(props, children)
end

function theme.divider(width: number?, height: number?)
  local props: { [string]: any } = {
    fill = theme.tokens.divider,
    height = height or 1,
  }
  if width then
    props.width = width
  end
  return ui.row(props, {})
end

function theme.headerRow(
  figCode: string,
  title: string,
  trailing: any,
  opts: { titleColor: string?, titleGap: number? }?
)
  local titleColor = (opts and opts.titleColor) or theme.tokens.textSecondary
  local titleGap = (opts and opts.titleGap) or 6
  local trailingNode = if type(trailing) == "string"
    then ui.label({
      text = trailing,
      fontFamily = theme.fonts.mono,
      fontSize = 9,
      fontWeight = "medium",
      color = theme.tokens.textSecondary,
    })
    else trailing

  return ui.row({ justify = "space_between", align = "center" }, {
    ui.row({ gap = titleGap, align = "center" }, {
      ui.label({
        text = figCode,
        fontFamily = theme.fonts.mono,
        fontSize = 9.5,
        fontWeight = "bold",
        color = theme.tokens.accentPrimary,
      }),
      ui.label({
        text = title,
        fontFamily = theme.fonts.mono,
        fontSize = 9.5,
        fontWeight = "medium",
        color = titleColor,
      }),
    }),
    trailingNode,
  })
end

function theme.labeledActionButton(opts: {
  key: string,
  label: string,
  glyphName: string,
  command: { string },
  fill: string?,
  border: string?,
  glyphColor: string?,
  labelColor: string?,
  flexGrow: number?,
})
  local fill = opts.fill or theme.tokens.buttonFill
  local border = opts.border or theme.tokens.buttonBorder
  local labelColor = opts.labelColor or theme.tokens.textPrimary
  local glyphColor = opts.glyphColor or labelColor

  return ui.row({
    key = opts.key,
    flexGrow = opts.flexGrow or 1,
    height = 26,
    paddingH = 6,
    radius = 4,
    fill = fill,
    border = border,
    borderWidth = 1,
    gap = 4,
    align = "center",
    justify = "center",
    onClick = function()
      noctalia.runAsync(opts.command)
    end,
  }, {
    ui.glyph({ name = opts.glyphName, size = 12, color = glyphColor }),
    ui.label({
      text = opts.label,
      fontFamily = theme.fonts.mono,
      fontSize = 9.5,
      fontWeight = "bold",
      color = labelColor,
    }),
  })
end

return theme

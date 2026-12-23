#!/usr/bin/env bash
set -euo pipefail

usage() {
    printf 'Usage: %s [--target] <gtk3|gtk4|firefox|all>\n' "$0" >&2
    exit 2
}

target=""
while [ "$#" -gt 0 ]; do
    case "$1" in
        --target)
            [ "$#" -ge 2 ] || usage
            target="$2"
            shift 2
            ;;
        --target=*)
            target="${1#--target=}"
            shift
            ;;
        gtk3|gtk4|firefox|all)
            target="$1"
            shift
            ;;
        -h|--help)
            usage
            ;;
        *)
            usage
            ;;
    esac
done

case "$target" in
    gtk3|gtk4|firefox|all) ;;
    *) usage ;;
esac

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
cache_home="${XDG_CACHE_HOME:-$HOME/.cache}"
templates_dir="$config_home/noctalia/templates/umbriel-gtk"
umbriel_config="$config_home/umbriel/config.toml"
darkly_rc="$config_home/darklyrc"
cache_dir="$cache_home/noctalia/umbriel-gtk"

number() {
    case "$1" in
        ''|*[!0-9-]*) printf '%s' "${2:-0}" ;;
        *) printf '%s' "$1" ;;
    esac
}

# Parse Umbriel config.toml in a single awk pass.
raw_height=""
raw_size=""
raw_gap=""
raw_padding=""
raw_button_radius=""
raw_corner_radius=""

if [ -f "$umbriel_config" ]; then
    IFS=$'\t' read -r raw_height raw_size raw_gap raw_padding raw_button_radius raw_corner_radius < <(
        awk '
            /^\[/ {
                section = $0
                sub(/^[[:space:]]*\[/, "", section)
                sub(/\][[:space:]]*(#.*)?$/, "", section)
                next
            }
            /^[[:space:]]*[A-Za-z0-9_]+[[:space:]]*=/ {
                line = $0
                key = line
                sub(/^[[:space:]]*/, "", key)
                sub(/[[:space:]]*=.*$/, "", key)
                value = line
                sub(/^[^=]*=[[:space:]]*/, "", value)
                sub(/[[:space:]]*#.*$/, "", value)
                sub(/[[:space:]]+$/, "", value)
                gsub(/^["'"'"']|["'"'"']$/, "", value)
                full = section "." key
                if (!(full in vals)) {
                    vals[full] = value
                }
            }
            END {
                printf "%s\t%s\t%s\t%s\t%s\t%s\n",
                    vals["appearance.title_bar.height"],
                    vals["appearance.title_bar.button_size"],
                    vals["appearance.title_bar.button_gap"],
                    vals["appearance.title_bar.button_padding"],
                    vals["appearance.title_bar.button_corner_radius"],
                    vals["appearance.corner_radius"]
            }
        ' "$umbriel_config"
    )
fi

height=$(number "$raw_height" 28)
size=$(number "$raw_size" -1)
gap=$(number "$raw_gap" 8)
padding=$(number "$raw_padding" -1)
button_radius=$(number "$raw_button_radius" -1)
corner_radius=$(number "$raw_corner_radius" 10)

[ "$height" -lt 1 ] && height=28
[ "$gap" -lt 0 ] && gap=8

# Mirrors titleBarButtonDiameter() in umbriel's src/scene/ssd_frame_geometry.cpp.
if [ "$size" -ge 0 ]; then
    [ "$size" -lt 1 ] && size=1
    [ "$size" -gt "$height" ] && size=$height
    visual_size=$size
else
    visual_size=$(( (height + 1) / 2 ))
    [ "$visual_size" -lt 8 ] && visual_size=8
    if [ $(( (height - visual_size) % 2 )) -ne 0 ]; then
        if [ "$visual_size" -gt 8 ]; then
            visual_size=$(( visual_size - 1 ))
        else
            visual_size=$(( visual_size + 1 ))
        fi
    fi
    # Floor auto-derived diameter at 15px so glyphs remain crisp across toolkits.
    [ "$visual_size" -lt 15 ] && visual_size=15
fi

# WCAG 2.2 SC 2.5.8 (Target Size Minimum) / Technique C42:
# Separate the painted circle (visual_size) from the interactive hit box
# (target_size >= 24px) via symmetric transparent padding (hit_pad).
min_target=24
if [ "$visual_size" -lt "$min_target" ]; then
    hit_pad=$(( (min_target - visual_size + 1) / 2 ))
else
    hit_pad=0
fi
target_size=$(( visual_size + 2 * hit_pad ))

# Adjacent hit boxes already contribute 2 * hit_pad of visual separation between
# painted circles. Any remaining configured gap becomes outer spacing so
# center-to-center distance is always target_size + outer_gap >= 24px.
outer_gap=$(( gap - 2 * hit_pad ))
[ "$outer_gap" -lt 0 ] && outer_gap=0
gap_left=$(( outer_gap / 2 ))
gap_right=$(( outer_gap - gap_left ))

# Glyph sizing inside the painted circle.
glyph_size=$(( visual_size - 4 ))
[ "$glyph_size" -lt 8 ] && glyph_size=8
[ "$glyph_size" -gt "$visual_size" ] && glyph_size=$visual_size
glyph_pad=$(( (visual_size - glyph_size) / 2 ))

# Align outer edge padding with umbriel's titleBarLayout(), accounting for the
# button's own transparent hit padding.
vertical_inset=$(( (height - visual_size) / 2 ))
[ "$vertical_inset" -lt 0 ] && vertical_inset=0
corner_inset=0
if [ "$corner_radius" -gt "$vertical_inset" ]; then
    corner_inset=$(awk -v r="$corner_radius" -v y="$vertical_inset" \
        'BEGIN { d = r - sqrt(y * (2 * r - y)); c = int(d); if (c < d) c++; print c + 1 }')
fi
literal_padding=$padding
[ "$literal_padding" -lt 0 ] && literal_padding=$vertical_inset
[ "$literal_padding" -lt "$corner_inset" ] && literal_padding=$corner_inset
edge_padding=$(( literal_padding - hit_pad ))
[ "$edge_padding" -lt 0 ] && edge_padding=0

# Button corner radius follows window corner_radius when < 0, capped to a circle.
[ "$button_radius" -lt 0 ] && button_radius=$corner_radius
if [ "$button_radius" -ge $(( visual_size / 2 )) ]; then
    radius_css="9999px"
else
    radius_css="${button_radius}px"
fi

# Parse darklyrc in a single awk pass when generating GTK templates.
darkly_radius=14
darkly_button_px=34
darkly_outline=0
darkly_sunken_css="none"
darkly_check_radius=14
darkly_menu_focus_width=1

if [ "$target" != "firefox" ]; then
    raw_d_radius=""
    raw_d_button_height=""
    raw_d_full_outline=""
    raw_d_sunken=""
    raw_d_new_checkbox=""
    raw_d_menu_focus=""

    if [ -f "$darkly_rc" ]; then
        IFS=$'\t' read -r raw_d_radius raw_d_button_height raw_d_full_outline raw_d_sunken raw_d_new_checkbox raw_d_menu_focus < <(
            awk '
                /^\[/ {
                    section = $0
                    sub(/^[[:space:]]*\[/, "", section)
                    sub(/\][[:space:]]*(#.*)?$/, "", section)
                    next
                }
                /^[[:space:]]*[A-Za-z0-9_]+[[:space:]]*=/ {
                    line = $0
                    key = line
                    sub(/^[[:space:]]*/, "", key)
                    sub(/[[:space:]]*=.*$/, "", key)
                    value = line
                    sub(/^[^=]*=[[:space:]]*/, "", value)
                    sub(/[[:space:]]*#.*$/, "", value)
                    sub(/[[:space:]]+$/, "", value)
                    gsub(/^["'"'"']|["'"'"']$/, "", value)
                    full = section "." key
                    if (!(full in vals)) {
                        vals[full] = value
                    }
                }
                END {
                    printf "%s\t%s\t%s\t%s\t%s\t%s\n",
                        vals["Common.CornerRadius"],
                        vals["Common.ButtonHeight"],
                        vals["Style.FullOutline"],
                        vals["Common.SunkenEffect"],
                        vals["Common.UseNewCheckBox"],
                        vals["Style.MenuItemDrawStrongFocus"]
                }
            ' "$darkly_rc"
        )
    fi

    darkly_radius=$(number "$raw_d_radius" 14)
    darkly_button_height=$(number "$raw_d_button_height" 1)
    darkly_button_px=$(awk -v v="$darkly_button_height" \
        'BEGIN { h = v * 34; if (h < 0) h = 0; printf "%d", int(h + 0.5) }')

    case "$raw_d_full_outline" in
        true|True|TRUE|1) darkly_outline=1 ;;
        *) darkly_outline=0 ;;
    esac

    case "$raw_d_sunken" in
        true|True|TRUE|1) darkly_sunken_css="inset 0 1px 2px rgba(0,0,0,0.45)" ;;
        *) darkly_sunken_css="none" ;;
    esac

    case "$raw_d_new_checkbox" in
        true|True|TRUE|1|"") darkly_check_radius=$darkly_radius ;;
        *) darkly_check_radius=0 ;;
    esac

    case "$raw_d_menu_focus" in
        false|False|FALSE|0) darkly_menu_focus_width=0 ;;
        *) darkly_menu_focus_width=1 ;;
    esac
fi

mkdir -p "$cache_dir"

render_gtk3() {
    local template="$templates_dir/gtk3-buttons.css"
    local input_file="$cache_dir/gtk3-buttons-input.css"
    local extras_template="$templates_dir/gtk3-extras.css"

    sed \
        -e "s/__UMBRIEL_BUTTON_SIZE__/${visual_size}/g" \
        -e "s/__UMBRIEL_TARGET_SIZE__/${target_size}/g" \
        -e "s/__UMBRIEL_HIT_PAD__/${hit_pad}/g" \
        -e "s/__UMBRIEL_BUTTON_RADIUS__/${radius_css}/g" \
        -e "s/__UMBRIEL_BUTTON_PADDING__/${edge_padding}/g" \
        -e "s/__UMBRIEL_BUTTON_GAP_LEFT__/${gap_left}/g" \
        -e "s/__UMBRIEL_BUTTON_GAP_RIGHT__/${gap_right}/g" \
        -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
        -e "s/__DARKLY_BUTTON_HEIGHT__/${darkly_button_px}/g" \
        -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
        -e "s/__DARKLY_SUNKEN_SHADOW__/${darkly_sunken_css}/g" \
        -e "s/__DARKLY_CHECK_RADIUS__/${darkly_check_radius}/g" \
        -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
        "$template" > "$input_file"

    if [ -f "$extras_template" ]; then
        sed \
            -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
            -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
            "$extras_template" > "$cache_dir/gtk3-extras-input.css"
    fi

    printf '%s\n' "$input_file"
}

render_gtk4() {
    local template="$templates_dir/gtk4-buttons.css"
    local input_file="$cache_dir/gtk4-input.css"
    local extras_template="$templates_dir/gtk4-extras.css"

    sed \
        -e "s/__UMBRIEL_BUTTON_SIZE__/${visual_size}/g" \
        -e "s/__UMBRIEL_TARGET_SIZE__/${target_size}/g" \
        -e "s/__UMBRIEL_HIT_PAD__/${hit_pad}/g" \
        -e "s/__UMBRIEL_GLYPH_SIZE__/${glyph_size}/g" \
        -e "s/__UMBRIEL_BUTTON_RADIUS__/${radius_css}/g" \
        -e "s/__UMBRIEL_BUTTON_GAP__/${outer_gap}/g" \
        -e "s/__UMBRIEL_EDGE_PADDING__/${edge_padding}/g" \
        -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
        -e "s/__DARKLY_BUTTON_HEIGHT__/${darkly_button_px}/g" \
        -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
        -e "s/__DARKLY_SUNKEN_SHADOW__/${darkly_sunken_css}/g" \
        -e "s/__DARKLY_CHECK_RADIUS__/${darkly_check_radius}/g" \
        -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
        "$template" > "$input_file"

    if [ -f "$extras_template" ]; then
        sed \
            -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
            -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
            -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
            "$extras_template" > "$cache_dir/gtk4-extras-input.css"
    fi

    printf '%s\n' "$input_file"
}

render_firefox() {
    local template="$templates_dir/firefox-buttons.css"
    local input_file="$cache_dir/firefox-buttons-input.css"

    sed \
        -e "s/__UMBRIEL_BUTTON_SIZE__/${visual_size}/g" \
        -e "s/__UMBRIEL_TARGET_SIZE__/${target_size}/g" \
        -e "s/__UMBRIEL_HIT_PAD__/${hit_pad}/g" \
        -e "s/__UMBRIEL_GLYPH_PAD__/${glyph_pad}/g" \
        -e "s/__UMBRIEL_BUTTON_RADIUS__/${radius_css}/g" \
        -e "s/__UMBRIEL_BUTTON_GAP_LEFT__/${gap_left}/g" \
        -e "s/__UMBRIEL_BUTTON_GAP_RIGHT__/${gap_right}/g" \
        "$template" > "$input_file"

    printf '%s\n' "$input_file"
}

case "$target" in
    gtk3) render_gtk3 ;;
    gtk4) render_gtk4 ;;
    firefox) render_firefox ;;
    all)
        render_gtk3
        render_gtk4
        render_firefox
        ;;
esac

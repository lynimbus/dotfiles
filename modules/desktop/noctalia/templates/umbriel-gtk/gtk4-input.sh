#!/usr/bin/env bash
set -euo pipefail

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
template="$config_home/noctalia/templates/umbriel-gtk/gtk4-buttons.css"
umbriel_config="$config_home/umbriel/config.toml"
input_file="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk/gtk4-input.css"

read_toml_batch() {
    local file="$1" specs="$2"
    [ -f "$file" ] || return 0
    awk -v specs="$specs" '
        BEGIN {
            n = split(specs, items, "|")
            for (i = 1; i <= n; i++) {
                sep = index(items[i], ":")
                sec = "[" substr(items[i], 1, sep - 1) "]"
                key = substr(items[i], sep + 1)
                id = sec SUBSEP key
                want[id] = 1
                order[i] = id
            }
        }
        /^\[/ {
            section = $0
            next
        }
        section != "" && index($0, "=") > 0 {
            k = $0
            sub(/=.*$/, "", k)
            gsub(/^[[:space:]]+|[[:space:]]+$/, "", k)
            id = section SUBSEP k
            if ((id in want) && !(id in val)) {
                value = $0
                sub(/^[^=]*=[[:space:]]*/, "", value)
                sub(/[[:space:]]*#.*$/, "", value)
                gsub(/^["'"'"']|["'"'"']$/, "", value)
                val[id] = value
            }
        }
        END {
            for (i = 1; i <= n; i++) {
                print (order[i] in val ? val[order[i]] : "")
            }
        }
    ' "$file"
}

number() {
    case "$1" in
        ''|*[!0-9-]*) printf '%s' "${2:-0}" ;;
        *) printf '%s' "$1" ;;
    esac
}

raw_height="" raw_size="" raw_gap="" raw_button_radius="" raw_corner_radius=""
if [ -f "$umbriel_config" ]; then
    {
        IFS= read -r raw_height
        IFS= read -r raw_size
        IFS= read -r raw_gap
        IFS= read -r raw_button_radius
        IFS= read -r raw_corner_radius
    } < <(read_toml_batch "$umbriel_config" \
        "appearance.title_bar:height|appearance.title_bar:button_size|appearance.title_bar:button_gap|appearance.title_bar:button_corner_radius|appearance:corner_radius")
fi

height=$(number "$raw_height" 28)
size=$(number "$raw_size" -1)
gap=$(number "$raw_gap" 8)
button_radius=$(number "$raw_button_radius" -1)
corner_radius=$(number "$raw_corner_radius" 10)

darkly_rc="${XDG_CONFIG_HOME:-$HOME/.config}/darklyrc"
raw_darkly_radius="" raw_darkly_button_height="" darkly_full_outline=""
darkly_sunken="" darkly_new_checkbox="" darkly_menu_focus=""
if [ -f "$darkly_rc" ]; then
    {
        IFS= read -r raw_darkly_radius
        IFS= read -r raw_darkly_button_height
        IFS= read -r darkly_full_outline
        IFS= read -r darkly_sunken
        IFS= read -r darkly_new_checkbox
        IFS= read -r darkly_menu_focus
    } < <(read_toml_batch "$darkly_rc" \
        "Common:CornerRadius|Common:ButtonHeight|Style:FullOutline|Common:SunkenEffect|Common:UseNewCheckBox|Style:MenuItemDrawStrongFocus")
fi

darkly_radius=$(number "$raw_darkly_radius" 14)
darkly_button_height=$(number "$raw_darkly_button_height" 1)
darkly_button_px=$(awk -v v="$darkly_button_height" 'BEGIN { h = v * 34; if (h < 0) h = 0; printf "%d", int(h + 0.5) }')
case "$darkly_full_outline" in true|True|TRUE|1) darkly_outline=1 ;; *) darkly_outline=0 ;; esac

case "$darkly_sunken" in true|True|TRUE|1) darkly_sunken_css="inset 0 1px 2px rgba(0,0,0,0.45)" ;; *) darkly_sunken_css="none" ;; esac

case "$darkly_new_checkbox" in true|True|TRUE|1|"") darkly_check_radius=$darkly_radius ;; *) darkly_check_radius=0 ;; esac

case "$darkly_menu_focus" in false|False|FALSE|0) darkly_menu_focus_width=0 ;; *) darkly_menu_focus_width=1 ;; esac

[ "$height" -lt 1 ] && height=28

# Mirrors titleBarButtonDiameter() in umbriel's src/scene/ssd_frame_geometry.cpp.
if [ "$size" -ge 0 ]; then
    [ "$size" -lt 1 ] && size=1
    [ "$size" -gt "$height" ] && size=$height
    diameter=$size
else
    diameter=$(( (height + 1) / 2 ))
    [ "$diameter" -lt 8 ] && diameter=8
    if [ $(( (height - diameter) % 2 )) -ne 0 ]; then
        if [ "$diameter" -gt 8 ]; then
            diameter=$(( diameter - 1 ))
        else
            diameter=$(( diameter + 1 ))
        fi
    fi
fi

# button_corner_radius < 0 follows the window corner_radius; libadwaita caps the
# radius at half the button, which turns it into a circle.
[ "$button_radius" -lt 0 ] && button_radius=$corner_radius
if [ "$button_radius" -ge $(( diameter / 2 )) ]; then
    css_radius="9999px"
else
    css_radius="${button_radius}px"
fi

[ "$gap" -lt 0 ] && gap=8

# 派生值下限 15px：14 补到 15，15/16 保持
if [ "$diameter" -lt 15 ]; then
    diameter=15
fi
gap=$(( gap + 1 ))

mkdir -p "$(dirname "$input_file")"
sed \
    -e "s/__UMBRIEL_BUTTON_SIZE__/${diameter}/g" \
    -e "s/__UMBRIEL_BUTTON_RADIUS__/${css_radius}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP__/${gap}/g" \
    -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
    -e "s/__DARKLY_BUTTON_HEIGHT__/${darkly_button_px}/g" \
    -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
    -e "s/__DARKLY_SUNKEN_SHADOW__/${darkly_sunken_css}/g" \
    -e "s/__DARKLY_CHECK_RADIUS__/${darkly_check_radius}/g" \
    -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
    "$template" > "$input_file"

extras_template="$config_home/noctalia/templates/umbriel-gtk/gtk4-extras.css"
if [ -f "$extras_template" ]; then
    sed \
        -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
        -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
        -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
        "$extras_template" > "$(dirname "$input_file")/gtk4-extras-input.css"
fi

printf '%s\n' "$input_file"

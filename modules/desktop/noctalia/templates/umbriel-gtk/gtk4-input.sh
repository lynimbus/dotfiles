#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source-path=SCRIPTDIR
# shellcheck source=common.sh
source "$script_dir/common.sh"

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
template="$config_home/noctalia/templates/umbriel-gtk/gtk4-buttons.css"
umbriel_config="$config_home/umbriel/config.toml"
input_file="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk/gtk4-input.css"

height=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "height")" 28)
size=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "button_size")" -1)
gap=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "button_gap")" 8)
button_radius=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "button_corner_radius")" -1)
corner_radius=$(number "$(read_toml "$umbriel_config" "appearance" "corner_radius")" 10)

load_darkly_settings "$config_home"

[ "$height" -lt 1 ] && height=28
diameter=$(compute_button_diameter "$height" "$size")

# Compute CSS radius before clamping diameter >= 15 so libadwaita caps the
# radius against the unclamped button diameter.
css_radius=$(format_button_radius_css "$button_radius" "$corner_radius" "$diameter")

[ "$gap" -lt 0 ] && gap=8

# Enforce a 15px minimum diameter (14 bumps to 15; 15 and above are kept).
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

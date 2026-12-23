#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source-path=SCRIPTDIR
# shellcheck source=common.sh
source "$script_dir/common.sh"

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
template="$config_home/noctalia/templates/umbriel-gtk/firefox-buttons.css"
umbriel_config="$config_home/umbriel/config.toml"
input_file="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk/firefox-buttons-input.css"

height=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "height")" 28)
size=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "button_size")" -1)
gap=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "button_gap")" 8)
button_radius=$(number "$(read_toml "$umbriel_config" "appearance.title_bar" "button_corner_radius")" -1)
corner_radius=$(number "$(read_toml "$umbriel_config" "appearance" "corner_radius")" 10)

[ "$height" -lt 1 ] && height=28
diameter=$(compute_button_diameter "$height" "$size")

css_radius=$(format_button_radius_css "$button_radius" "$corner_radius" "$diameter")

[ "$gap" -lt 0 ] && gap=8

# Enforce a 15px minimum diameter (14 bumps to 15; 15 and above are kept).
if [ "$diameter" -lt 15 ]; then
    diameter=15
fi
gap_half=$(( gap / 2 + 1 ))

mkdir -p "$(dirname "$input_file")"
sed \
    -e "s/__UMBRIEL_BUTTON_SIZE__/${diameter}/g" \
    -e "s/__UMBRIEL_BUTTON_RADIUS__/${css_radius}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP_HALF__/${gap_half}/g" \
    "$template" > "$input_file"

printf '%s\n' "$input_file"

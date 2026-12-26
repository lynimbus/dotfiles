#!/usr/bin/env bash
set -euo pipefail

if [[ "${BASH_SOURCE[0]}" == /* ]]; then
    script_dir="${BASH_SOURCE[0]%/*}"
else
    script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
fi
# shellcheck source-path=SCRIPTDIR
# shellcheck source=common.sh
source "$script_dir/common.sh"

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
template="$config_home/noctalia/templates/umbriel-gtk/gtk4-buttons.css"
extras_template="$config_home/noctalia/templates/umbriel-gtk/gtk4-extras.css"
umbriel_config="$config_home/umbriel/config.toml"
darkly_rc="$config_home/darklyrc"
cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk"
input_file="$cache_dir/gtk4-input.css"
extras_output="$cache_dir/gtk4-extras-input.css"
stamp_file="${input_file}.stamp"

outputs=("$input_file")
if [ -f "$extras_template" ]; then
    outputs+=("$extras_output")
fi

if inputs_are_fresh "$stamp_file" "${outputs[@]}" -- \
    "$script_dir/gtk4-input.sh" \
    "$script_dir/common.sh" \
    "$template" \
    "$extras_template" \
    "$umbriel_config" \
    "$darkly_rc"; then
    printf '%s\n' "$input_file"
    exit 0
fi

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

mkdir -p "$cache_dir"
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

if [ -f "$extras_template" ]; then
    sed \
        -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
        -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
        -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
        "$extras_template" > "$extras_output"
fi

write_inputs_stamp "$stamp_file"
printf '%s\n' "$input_file"

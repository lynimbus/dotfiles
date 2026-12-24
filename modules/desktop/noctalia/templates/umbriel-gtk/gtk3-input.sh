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
template="$config_home/noctalia/templates/umbriel-gtk/gtk3-buttons.css"
extras_template="$config_home/noctalia/templates/umbriel-gtk/gtk3-extras.css"
umbriel_config="$config_home/umbriel/config.toml"
darkly_rc="$config_home/darklyrc"
cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk"
input_file="$cache_dir/gtk3-buttons-input.css"
extras_output="$cache_dir/gtk3-extras-input.css"
stamp_file="${input_file}.stamp"

outputs=("$input_file")
if [ -f "$extras_template" ]; then
    outputs+=("$extras_output")
fi

if inputs_are_fresh "$stamp_file" "${outputs[@]}" -- \
    "$script_dir/gtk3-input.sh" \
    "$script_dir/common.sh" \
    "$template" \
    "$extras_template" \
    "$umbriel_config" \
    "$darkly_rc"; then
    printf '%s\n' "$input_file"
    exit 0
fi

# Computes the horizontal inset needed so the outermost button clears the
# rounded window corner at vertical offset y, matching umbriel's titleBarLayout().
compute_corner_inset() {
    local r="$1" y="$2"
    if [ "$r" -le "$y" ]; then
        printf '0'
        return 0
    fi
    awk -v r="$r" -v y="$y" 'BEGIN {
        d = r - sqrt(y * (2 * r - y))
        c = int(d)
        if (c < d) c++
        print c + 1
    }'
}

raw_height="" raw_size="" raw_gap="" raw_padding="" raw_corner_radius="" raw_button_radius=""
if [ -f "$umbriel_config" ]; then
    {
        IFS= read -r raw_height
        IFS= read -r raw_size
        IFS= read -r raw_gap
        IFS= read -r raw_padding
        IFS= read -r raw_corner_radius
        IFS= read -r raw_button_radius
    } < <(read_toml_batch "$umbriel_config" \
        "appearance.title_bar:height|appearance.title_bar:button_size|appearance.title_bar:button_gap|appearance.title_bar:button_padding|appearance:corner_radius|appearance.title_bar:button_corner_radius")
fi

height=$(number "$raw_height" 28)
size=$(number "$raw_size" -1)
gap=$(number "$raw_gap" 8)
padding=$(number "$raw_padding" -1)
corner_radius=$(number "$raw_corner_radius" 0)
button_radius=$(number "$raw_button_radius" -1)

load_darkly_settings "$config_home"

[ "$height" -lt 1 ] && height=28
diameter=$(compute_button_diameter "$height" "$size")

[ "$gap" -lt 0 ] && gap=8
# Enforce a 15px minimum diameter to match GTK4 and Firefox/Zen button sizing.
if [ "$diameter" -lt 15 ]; then
    diameter=15
fi

# Match umbriel's titleBarLayout(): outer padding is max(button_padding, corner_inset),
# and button_gap is split across each button's left and right CSS margins.
vertical_inset=$(( (height - diameter) / 2 ))
[ "$vertical_inset" -lt 0 ] && vertical_inset=0
corner_inset=$(compute_corner_inset "$corner_radius" "$vertical_inset")

literal_padding=$padding
[ "$literal_padding" -lt 0 ] && literal_padding=$vertical_inset
[ "$literal_padding" -lt "$corner_inset" ] && literal_padding=$corner_inset

# Subtract 3px per side to compensate for GTK3/adw-gtk3's built-in 3px titlebutton
# spacing. For even gaps the right margin gets +1px (e.g. gap=8 -> left 1, right 2);
# for odd gaps both sides are equal (e.g. gap=9 -> left 2, right 2).
base=$(( gap / 2 - 3 ))
[ "$base" -lt 0 ] && base=0
if [ $(( gap % 2 )) -eq 0 ]; then
    gap_left=$base
    gap_right=$(( base + 1 ))
else
    gap_left=$(( base + 1 ))
    gap_right=$(( base + 1 ))
fi

# Subtract 3px to compensate for GTK3/adw-gtk3's built-in 3px headerbar edge padding.
literal_padding=$(( literal_padding - 3 ))
[ "$literal_padding" -lt 0 ] && literal_padding=0

css_radius=$(format_button_radius_css "$button_radius" "$corner_radius" "$diameter")

mkdir -p "$cache_dir"
sed \
    -e "s/__UMBRIEL_BUTTON_SIZE__/${diameter}/g" \
    -e "s/__UMBRIEL_BUTTON_RADIUS__/${css_radius}/g" \
    -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
    -e "s/__DARKLY_BUTTON_HEIGHT__/${darkly_button_px}/g" \
    -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
    -e "s/__DARKLY_SUNKEN_SHADOW__/${darkly_sunken_css}/g" \
    -e "s/__DARKLY_CHECK_RADIUS__/${darkly_check_radius}/g" \
    -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
    -e "s/__UMBRIEL_BUTTON_PADDING__/${literal_padding}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP_LEFT__/${gap_left}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP_RIGHT__/${gap_right}/g" \
    "$template" > "$input_file"

if [ -f "$extras_template" ]; then
    sed \
        -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
        -e "s/__DARKLY_MENU_FOCUS__/${darkly_menu_focus_width}/g" \
        "$extras_template" > "$extras_output"
fi

write_inputs_stamp "$stamp_file"
printf '%s\n' "$input_file"

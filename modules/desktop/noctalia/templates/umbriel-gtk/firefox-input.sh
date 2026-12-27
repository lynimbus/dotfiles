#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source-path=SCRIPTDIR
# shellcheck source=common.sh
source "$script_dir/common.sh"

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
template="$config_home/noctalia/templates/umbriel-gtk/firefox-buttons.css"
input_file="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk/firefox-buttons-input.css"

load_umbriel_titlebar_geometry "$config_home" 10 0
gap_half=$(( gap / 2 + 1 ))

mkdir -p "$(dirname "$input_file")"
sed \
    -e "s/__UMBRIEL_BUTTON_SIZE__/${diameter}/g" \
    -e "s/__UMBRIEL_BUTTON_RADIUS__/${css_radius}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP_HALF__/${gap_half}/g" \
    "$template" > "$input_file"

printf '%s\n' "$input_file"

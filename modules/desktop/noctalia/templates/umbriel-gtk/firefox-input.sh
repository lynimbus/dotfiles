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
template="$config_home/noctalia/templates/umbriel-gtk/firefox-buttons.css"
umbriel_config="$config_home/umbriel/config.toml"
cache_dir="${XDG_CACHE_HOME:-$HOME/.cache}/noctalia/umbriel-gtk"
input_file="$cache_dir/firefox-buttons-input.css"
stamp_file="${input_file}.stamp"

if inputs_are_fresh "$stamp_file" "$input_file" -- \
    "$script_dir/firefox-input.sh" \
    "$script_dir/common.sh" \
    "$template" \
    "$umbriel_config"; then
    printf '%s\n' "$input_file"
    exit 0
fi

load_umbriel_titlebar_geometry "$config_home" 10 0
gap_half=$(( gap / 2 + 1 ))

mkdir -p "$cache_dir"
sed \
    -e "s/__UMBRIEL_BUTTON_SIZE__/${diameter}/g" \
    -e "s/__UMBRIEL_BUTTON_RADIUS__/${css_radius}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP_HALF__/${gap_half}/g" \
    "$template" > "$input_file"

write_inputs_stamp "$stamp_file"
printf '%s\n' "$input_file"

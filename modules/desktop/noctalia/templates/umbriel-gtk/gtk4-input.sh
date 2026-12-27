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

load_umbriel_titlebar_geometry "$config_home" 10 0
load_darkly_settings "$config_home"
gap=$(( gap + 1 ))

mkdir -p "$cache_dir"
sed \
    -e "s/__UMBRIEL_BUTTON_SIZE__/${diameter}/g" \
    -e "s/__UMBRIEL_BUTTON_RADIUS__/${css_radius}/g" \
    -e "s/__UMBRIEL_BUTTON_GAP__/${gap}/g" \
    "$template" > "$input_file"

if [ -f "$extras_template" ]; then
    sed \
        -e "s/__DARKLY_CORNER_RADIUS__/${darkly_radius}/g" \
        -e "s/__DARKLY_OUTLINE_WIDTH__/${darkly_outline}/g" \
        -e "s/__DARKLY_OUTLINE_SHADOW__/${darkly_outline_shadow}/g" \
        "$extras_template" > "$extras_output"
fi

write_inputs_stamp "$stamp_file"
printf '%s\n' "$input_file"

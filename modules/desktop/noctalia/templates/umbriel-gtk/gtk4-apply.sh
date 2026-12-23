#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source-path=SCRIPTDIR
# shellcheck source=common.sh
source "$script_dir/common.sh"

config_dir="${XDG_CONFIG_HOME:-$HOME/.config}"
ensure_css_imports "$config_dir/gtk-4.0/gtk.css" \
    '@import url("umbriel.css");' \
    '@import url("umbriel-extras.css");'

#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source-path=SCRIPTDIR
# shellcheck source=common.sh
source "$script_dir/common.sh"

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
cache="${XDG_CACHE_HOME:-$HOME/.cache}"
buttons_css="$cache/noctalia/umbriel-gtk/firefox-buttons.css"
import_line='@import url("umbriel-buttons.css");'

tmp=""
trap 'rm -f "${tmp:-}"' EXIT

find_browser_profiles() {
    local cfg_home="$1" prefs
    while IFS= read -r prefs; do
        printf '%s\n' "$(dirname "$prefs")"
    done < <(
        find \
            "$HOME/.mozilla/firefox" \
            "$HOME/.var/app/org.mozilla.firefox" \
            "$HOME/.librewolf" \
            "$HOME/.zen" \
            "$HOME/.var/app/app.zen_browser.zen" \
            "$cfg_home/zen" \
            -maxdepth 6 -type f -name prefs.js 2>/dev/null
    )
}

# Flatpak browsers cannot read the host cache dir, so keep the CSS next to
# userChrome.css and import it with a relative URL.
sync_profile_css() {
    local src_css="$1" chrome_dir="$2"
    local target="$chrome_dir/umbriel-buttons.css"
    if ! cmp -s "$src_css" "$target"; then
        cat "$src_css" >"$target"
    fi
}

# Inserts the import after the last @import so these rules load after Zen's own
# userChrome styles and win the colour cascade.
rewrite_user_chrome() {
    local user_chrome="$1" imp="$2"
    touch "$user_chrome"

    # Drop the old absolute-path import from earlier versions.
    if grep -qF 'umbriel-gtk/firefox-buttons.css' "$user_chrome"; then
        sed -i '/umbriel-gtk\/firefox-buttons\.css/d' "$user_chrome"
    fi

    tmp="$(mktemp "${user_chrome}.tmp.XXXXXX")"
    awk -v imp="$imp" '
        {
            if ($0 == imp) next
            lines[++n] = $0
            if ($0 ~ /^[[:space:]]*@import/) last = n
        }
        END {
            if (n == 0) {
                print imp
                exit
            }
            for (i = 1; i <= n; i++) {
                print lines[i]
                if (i == last) print imp
            }
            if (last == 0) print imp
        }
    ' "$user_chrome" >"$tmp"
    cat "$tmp" >"$user_chrome"
    rm -f "$tmp"
    tmp=""
}

ensure_user_js_pref() {
    local user_js="$1"
    touch "$user_js"
    if ! grep -q 'toolkit.legacyUserProfileCustomizations.stylesheets' "$user_js"; then
        [ -s "$user_js" ] && [ -n "$(tail -c1 "$user_js")" ] && echo >>"$user_js"
        printf '%s\n' 'user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);' >>"$user_js"
    fi
}

[ -f "$buttons_css" ] || exit 0

profiles=()
while IFS= read -r profile; do
    profiles+=("$profile")
done < <(find_browser_profiles "$config_home")

[ "${#profiles[@]}" -eq 0 ] && exit 0

for profile in "${profiles[@]}"; do
    chrome="$profile/chrome"
    mkdir -p "$chrome"
    sync_profile_css "$buttons_css" "$chrome"
    rewrite_user_chrome "$chrome/userChrome.css" "$import_line"
    ensure_user_js_pref "$profile/user.js"
done

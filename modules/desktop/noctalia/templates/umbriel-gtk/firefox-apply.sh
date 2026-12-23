#!/usr/bin/env bash
set -euo pipefail

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
cache="${XDG_CACHE_HOME:-$HOME/.cache}"
buttons_css="$cache/noctalia/umbriel-gtk/firefox-buttons.css"
import_line='@import url("umbriel-buttons.css");'
legacy_import_pattern='umbriel-gtk/firefox-buttons.css'

tmp=""
trap 'if [ -n "$tmp" ]; then rm -f "$tmp"; fi' EXIT

profiles=()
declare -A seen_profiles=()

add_profile() {
    local dir="$1"
    local canonical
    canonical="$(realpath "$dir" 2>/dev/null || printf '%s' "$dir")"
    if [ -z "${seen_profiles[$canonical]+x}" ]; then
        seen_profiles["$canonical"]=1
        profiles+=("$canonical")
    fi
}

flush_profile_candidate() {
    local base_dir="$1" in_profile="$2" is_relative="$3" path="$4"
    local candidate

    if [ "$in_profile" -ne 1 ] || [ -z "$path" ]; then
        return 0
    fi

    if [ "$is_relative" = "0" ]; then
        candidate="$path"
    else
        candidate="$base_dir/$path"
    fi

    if [ -f "$candidate/prefs.js" ]; then
        add_profile "$candidate"
    fi
}

parse_profiles_ini() {
    local ini="$1"
    local base_dir
    base_dir="$(dirname "$ini")"
    local in_profile=0 is_relative=1 path="" line

    while IFS= read -r line || [ -n "$line" ]; do
        line="${line%$'\r'}"
        case "$line" in
            \[Profile*\])
                flush_profile_candidate "$base_dir" "$in_profile" "$is_relative" "$path"
                in_profile=1
                is_relative=1
                path=""
                ;;
            \[*\])
                flush_profile_candidate "$base_dir" "$in_profile" "$is_relative" "$path"
                in_profile=0
                is_relative=1
                path=""
                ;;
            IsRelative=*)
                is_relative="${line#IsRelative=}"
                ;;
            Path=*)
                path="${line#Path=}"
                ;;
        esac
    done <"$ini"

    flush_profile_candidate "$base_dir" "$in_profile" "$is_relative" "$path"
}

discover_profiles_in_roots() {
    local maxdepth="$1"
    shift

    local existing_roots=() root prefs
    for root in "$@"; do
        if [ -d "$root" ]; then
            existing_roots+=("$root")
        fi
    done

    if [ "${#existing_roots[@]}" -eq 0 ]; then
        return 0
    fi

    while IFS= read -r -d '' prefs; do
        add_profile "$(dirname "$prefs")"
    done < <(find -H "${existing_roots[@]}" -maxdepth "$maxdepth" -type f -name prefs.js -print0 2>/dev/null || true)
}

discover_profiles_from_inis() {
    local ini
    for ini in "$@"; do
        if [ -f "$ini" ]; then
            parse_profiles_ini "$ini"
        fi
    done
}

discover_profiles() {
    discover_profiles_in_roots 2 \
        "$HOME/.mozilla/firefox" \
        "$HOME/.librewolf" \
        "$HOME/.zen" \
        "$config_home/zen"

    discover_profiles_from_inis \
        "$HOME/.mozilla/firefox/profiles.ini" \
        "$HOME/.librewolf/profiles.ini" \
        "$HOME/.zen/profiles.ini" \
        "$config_home/zen/profiles.ini"

    discover_profiles_in_roots 4 \
        "$HOME/.var/app/org.mozilla.firefox" \
        "$HOME/.var/app/app.zen_browser.zen"

    discover_profiles_from_inis \
        "$HOME/.var/app/org.mozilla.firefox/.mozilla/firefox/profiles.ini" \
        "$HOME/.var/app/app.zen_browser.zen/.zen/profiles.ini" \
        "$HOME/.var/app/app.zen_browser.zen/config/zen/profiles.ini"
}

sync_buttons_css() {
    local chrome="$1"
    # Flatpak browsers cannot read the host cache dir, so keep the CSS next to
    # userChrome.css and import it with a relative URL.
    local target="$chrome/umbriel-buttons.css"
    if ! cmp -s "$buttons_css" "$target"; then
        cat "$buttons_css" >"$target"
    fi
}

sync_user_chrome() {
    local chrome="$1"
    local user_chrome="$chrome/userChrome.css"

    if [ ! -f "$user_chrome" ]; then
        printf '%s\n' "$import_line" >"$user_chrome"
        return 0
    fi

    # Drop the old absolute-path import from earlier versions and insert
    # after the last @import so these rules load after Zen's own
    # userChrome styles and win the colour cascade.
    tmp="$(mktemp "${user_chrome}.tmp.XXXXXX")"
    awk -v imp="$import_line" -v legacy="$legacy_import_pattern" '
        {
            if (index($0, legacy) > 0) next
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

    if ! cmp -s "$tmp" "$user_chrome"; then
        cat "$tmp" >"$user_chrome"
    fi
    rm -f "$tmp"
    tmp=""
}

ensure_user_js_pref() {
    local profile="$1"
    local user_js="$profile/user.js"

    if [ ! -f "$user_js" ] || ! grep -q 'toolkit.legacyUserProfileCustomizations.stylesheets' "$user_js"; then
        if [ -s "$user_js" ] && [ -n "$(tail -c1 "$user_js")" ]; then
            printf '\n' >>"$user_js"
        fi
        printf '%s\n' 'user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);' >>"$user_js"
    fi
}

patch_profile() {
    local profile="$1"
    local chrome="$profile/chrome"

    [ -d "$chrome" ] || mkdir -p "$chrome"
    sync_buttons_css "$chrome"
    sync_user_chrome "$chrome"
    ensure_user_js_pref "$profile"
}

main() {
    [ -f "$buttons_css" ] || return 0

    discover_profiles
    if [ "${#profiles[@]}" -eq 0 ]; then
        return 0
    fi

    local profile
    for profile in "${profiles[@]}"; do
        patch_profile "$profile"
    done
}

main "$@"

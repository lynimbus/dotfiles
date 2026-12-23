#!/usr/bin/env bash
set -euo pipefail

config_home="${XDG_CONFIG_HOME:-$HOME/.config}"
cache="${XDG_CACHE_HOME:-$HOME/.cache}"
buttons_css="$cache/noctalia/umbriel-gtk/firefox-buttons.css"
import_line='@import url("umbriel-buttons.css");'

[ -f "$buttons_css" ] || exit 0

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

parse_profiles_ini() {
    local ini="$1"
    local base_dir
    base_dir="$(dirname "$ini")"
    local in_profile=0 is_relative=1 path="" line candidate

    while IFS= read -r line || [ -n "$line" ]; do
        line="${line%$'\r'}"
        case "$line" in
            \[*\])
                if [ "$in_profile" -eq 1 ] && [ -n "$path" ]; then
                    if [ "$is_relative" = "0" ]; then
                        candidate="$path"
                    else
                        candidate="$base_dir/$path"
                    fi
                    if [ -f "$candidate/prefs.js" ]; then
                        add_profile "$candidate"
                    fi
                fi
                case "$line" in
                    \[Profile*\]) in_profile=1 ;;
                    *) in_profile=0 ;;
                esac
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

    if [ "$in_profile" -eq 1 ] && [ -n "$path" ]; then
        if [ "$is_relative" = "0" ]; then
            candidate="$path"
        else
            candidate="$base_dir/$path"
        fi
        if [ -f "$candidate/prefs.js" ]; then
            add_profile "$candidate"
        fi
    fi
}

user_chrome_is_ready() {
    local file="$1"
    local line has_import=0 seen_after_import=0

    [ -f "$file" ] || return 1

    while IFS= read -r line || [ -n "$line" ]; do
        if [[ "$line" == *'umbriel-gtk/firefox-buttons.css'* ]]; then
            return 1
        fi
        if [ "$line" = "$import_line" ]; then
            if [ "$has_import" -eq 1 ]; then
                return 1
            fi
            has_import=1
        elif [[ "$line" =~ ^[[:space:]]*@import ]]; then
            if [ "$has_import" -eq 1 ]; then
                seen_after_import=1
            fi
        fi
    done <"$file"

    [ "$has_import" -eq 1 ] && [ "$seen_after_import" -eq 0 ]
}

native_roots=()
for root in \
    "$HOME/.mozilla/firefox" \
    "$HOME/.librewolf" \
    "$HOME/.zen" \
    "$config_home/zen"; do
    if [ -d "$root" ]; then
        native_roots+=("$root")
    fi
done

if [ "${#native_roots[@]}" -gt 0 ]; then
    while IFS= read -r -d '' prefs; do
        add_profile "$(dirname "$prefs")"
    done < <(find -H "${native_roots[@]}" -maxdepth 2 -type f -name prefs.js -print0 2>/dev/null || true)

    for root in "${native_roots[@]}"; do
        if [ -f "$root/profiles.ini" ]; then
            parse_profiles_ini "$root/profiles.ini"
        fi
    done
fi

flatpak_roots=()
for root in \
    "$HOME/.var/app/org.mozilla.firefox" \
    "$HOME/.var/app/app.zen_browser.zen"; do
    if [ -d "$root" ]; then
        flatpak_roots+=("$root")
    fi
done

if [ "${#flatpak_roots[@]}" -gt 0 ]; then
    while IFS= read -r -d '' prefs; do
        add_profile "$(dirname "$prefs")"
    done < <(find -H "${flatpak_roots[@]}" -maxdepth 4 -type f -name prefs.js -print0 2>/dev/null || true)

    for ini in \
        "$HOME/.var/app/org.mozilla.firefox/.mozilla/firefox/profiles.ini" \
        "$HOME/.var/app/app.zen_browser.zen/.zen/profiles.ini" \
        "$HOME/.var/app/app.zen_browser.zen/config/zen/profiles.ini"; do
        if [ -f "$ini" ]; then
            parse_profiles_ini "$ini"
        fi
    done
fi

if [ "${#profiles[@]}" -eq 0 ]; then
    exit 0
fi

for profile in "${profiles[@]}"; do
    chrome="$profile/chrome"
    [ -d "$chrome" ] || mkdir -p "$chrome"

    # Flatpak browsers cannot read the host cache dir, so keep the CSS next to
    # userChrome.css and import it with a relative URL.
    target="$chrome/umbriel-buttons.css"
    if ! cmp -s "$buttons_css" "$target"; then
        cat "$buttons_css" >"$target"
    fi

    user_chrome="$chrome/userChrome.css"
    if [ ! -f "$user_chrome" ]; then
        printf '%s\n' "$import_line" >"$user_chrome"
    elif ! user_chrome_is_ready "$user_chrome"; then
        # Drop the old absolute-path import from earlier versions and insert
        # after the last @import so these rules load after Zen's own
        # userChrome styles and win the colour cascade.
        tmp="$(mktemp "${user_chrome}.tmp.XXXXXX")"
        awk -v imp="$import_line" '
            {
                if (index($0, "umbriel-gtk/firefox-buttons.css") > 0) next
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
    fi

    user_js="$profile/user.js"
    if [ ! -f "$user_js" ] || ! grep -q 'toolkit.legacyUserProfileCustomizations.stylesheets' "$user_js"; then
        [ -s "$user_js" ] && [ -n "$(tail -c1 "$user_js")" ] && echo >>"$user_js"
        printf '%s\n' 'user_pref("toolkit.legacyUserProfileCustomizations.stylesheets", true);' >>"$user_js"
    fi
done

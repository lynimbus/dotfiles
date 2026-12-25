#!/usr/bin/env bash
# Shared helper functions for the umbriel-gtk theming scripts. Sourced, not executed.

read_toml_batch() {
    local file="$1" specs="$2"
    [ -f "$file" ] || return 0
    awk -v specs="$specs" '
        BEGIN {
            n = split(specs, items, "|")
            for (i = 1; i <= n; i++) {
                sep = index(items[i], ":")
                sec = "[" substr(items[i], 1, sep - 1) "]"
                key = substr(items[i], sep + 1)
                id = sec SUBSEP key
                want[id] = 1
                order[i] = id
            }
        }
        /^\[/ {
            section = $0
            next
        }
        section != "" && index($0, "=") > 0 {
            k = $0
            sub(/=.*$/, "", k)
            gsub(/^[[:space:]]+|[[:space:]]+$/, "", k)
            id = section SUBSEP k
            if ((id in want) && !(id in val)) {
                value = $0
                sub(/^[^=]*=[[:space:]]*/, "", value)
                sub(/[[:space:]]*#.*$/, "", value)
                gsub(/^["'"'"']|["'"'"']$/, "", value)
                val[id] = value
            }
        }
        END {
            for (i = 1; i <= n; i++) {
                print (order[i] in val ? val[order[i]] : "")
            }
        }
    ' "$file"
}

number() {
    case "$1" in
        ''|*[!0-9-]*) printf '%s' "${2:-0}" ;;
        *) printf '%s' "$1" ;;
    esac
}

# Reads Darkly Qt style settings from darklyrc and populates caller variables.
load_darkly_settings() {
    local cfg_home="$1"
    local darkly_rc="$cfg_home/darklyrc"
    local raw_darkly_radius="" raw_darkly_button_height=""
    local darkly_button_height darkly_full_outline="" darkly_sunken="" darkly_new_checkbox="" darkly_menu_focus=""

    if [ -f "$darkly_rc" ]; then
        {
            IFS= read -r raw_darkly_radius
            IFS= read -r raw_darkly_button_height
            IFS= read -r darkly_full_outline
            IFS= read -r darkly_sunken
            IFS= read -r darkly_new_checkbox
            IFS= read -r darkly_menu_focus
        } < <(read_toml_batch "$darkly_rc" \
            "Common:CornerRadius|Common:ButtonHeight|Style:FullOutline|Common:SunkenEffect|Common:UseNewCheckBox|Style:MenuItemDrawStrongFocus")
    fi

    # shellcheck disable=SC2034 # variables below are read by sourcing scripts
    darkly_radius=$(number "$raw_darkly_radius" 14)
    darkly_button_height=$(number "$raw_darkly_button_height" 1)
    # shellcheck disable=SC2034
    darkly_button_px=$(awk -v v="$darkly_button_height" 'BEGIN { h = v * 34; if (h < 0) h = 0; printf "%d", int(h + 0.5) }')

    # shellcheck disable=SC2034
    case "$darkly_full_outline" in true|True|TRUE|1) darkly_outline=1 ;; *) darkly_outline=0 ;; esac

    # shellcheck disable=SC2034
    case "$darkly_sunken" in true|True|TRUE|1) darkly_sunken_css="inset 0 1px 2px rgba(0,0,0,0.45)" ;; *) darkly_sunken_css="none" ;; esac

    # shellcheck disable=SC2034
    case "$darkly_new_checkbox" in true|True|TRUE|1|"") darkly_check_radius=$darkly_radius ;; *) darkly_check_radius=0 ;; esac

    # shellcheck disable=SC2034
    case "$darkly_menu_focus" in false|False|FALSE|0) darkly_menu_focus_width=0 ;; *) darkly_menu_focus_width=1 ;; esac
}

# Reads Umbriel titlebar geometry from umbriel/config.toml and populates caller variables.
load_umbriel_titlebar_geometry() {
    local cfg_home="$1"
    local default_corner_radius="${2:-10}"
    local clamp_before_radius="${3:-0}"
    local umbriel_config="$cfg_home/umbriel/config.toml"
    local raw_height="" raw_size="" raw_gap="" raw_padding="" raw_corner_radius="" raw_button_radius=""
    local size button_radius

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

    # shellcheck disable=SC2034 # variables below are read by sourcing scripts
    height=$(number "$raw_height" 28)
    size=$(number "$raw_size" -1)
    gap=$(number "$raw_gap" 8)
    # shellcheck disable=SC2034
    padding=$(number "$raw_padding" -1)
    corner_radius=$(number "$raw_corner_radius" "$default_corner_radius")
    button_radius=$(number "$raw_button_radius" -1)

    [ "$height" -lt 1 ] && height=28
    # shellcheck disable=SC2034
    [ "$gap" -lt 0 ] && gap=8
    diameter=$(compute_button_diameter "$height" "$size")

    if [ "$clamp_before_radius" -eq 1 ]; then
        if [ "$diameter" -lt 15 ]; then
            diameter=15
        fi
        # shellcheck disable=SC2034
        css_radius=$(format_button_radius_css "$button_radius" "$corner_radius" "$diameter")
    else
        # shellcheck disable=SC2034
        css_radius=$(format_button_radius_css "$button_radius" "$corner_radius" "$diameter")
        if [ "$diameter" -lt 15 ]; then
            # shellcheck disable=SC2034
            diameter=15
        fi
    fi
}

# Mirrors titleBarButtonDiameter() in umbriel's src/scene/ssd_frame_geometry.cpp.
compute_button_diameter() {
    local height="$1" size="$2" diameter
    [ "$height" -lt 1 ] && height=28

    if [ "$size" -ge 0 ]; then
        [ "$size" -lt 1 ] && size=1
        [ "$size" -gt "$height" ] && size=$height
        diameter=$size
    else
        diameter=$(( (height + 1) / 2 ))
        [ "$diameter" -lt 8 ] && diameter=8
        if [ $(( (height - diameter) % 2 )) -ne 0 ]; then
            if [ "$diameter" -gt 8 ]; then
                diameter=$(( diameter - 1 ))
            else
                diameter=$(( diameter + 1 ))
            fi
        fi
    fi

    printf '%s' "$diameter"
}

# Formats button corner radius for CSS. A negative button_radius falls back to
# the window corner_radius, and any radius >= half the diameter becomes a circle.
format_button_radius_css() {
    local button_radius="$1" corner_radius="$2" diameter="$3"
    if [ "$button_radius" -lt 0 ]; then
        button_radius=$corner_radius
    fi
    if [ "$button_radius" -ge $(( diameter / 2 )) ]; then
        printf '9999px'
    else
        printf '%spx' "$button_radius"
    fi
}

# Ensures each @import line appears in the target GTK stylesheet before the
# first real CSS rule, then touches the stylesheet so running apps reload it.
ensure_css_imports() {
    local gtk_css="$1"
    shift

    mkdir -p "$(dirname "$gtk_css")"
    touch "$gtk_css"

    _umbriel_tmp=""
    trap 'rm -f "${_umbriel_tmp:-}"' EXIT

    local import_line
    for import_line in "$@"; do
        if grep -qxF "$import_line" "$gtk_css"; then
            continue
        fi

        _umbriel_tmp="$(mktemp "${gtk_css}.tmp.XXXXXX")"

        # Insert before the first real rule so the @import stays at the top of the file.
        awk -v imp="$import_line" '
            BEGIN { inserted = 0 }
            {
                line = $0
                if (!inserted &&
                    line !~ /^[[:space:]]*$/ &&
                    line !~ /^[[:space:]]*\/\*/ &&
                    line !~ /^[[:space:]]*\*/ &&
                    line !~ /^[[:space:]]*@import/) {
                    print imp
                    inserted = 1
                }
                print line
            }
            END { if (!inserted) print imp }
        ' "$gtk_css" >"$_umbriel_tmp"

        cat "$_umbriel_tmp" >"$gtk_css"
        rm -f "$_umbriel_tmp"
        _umbriel_tmp=""
    done

    # Ask GTK to re-read its user stylesheet so running apps pick up the new colors.
    touch "$gtk_css" 2>/dev/null || true
}

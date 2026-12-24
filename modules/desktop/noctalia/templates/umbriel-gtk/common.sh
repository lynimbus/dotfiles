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

# Computes a deterministic signature over input paths (recording presence,
# resolved symlink target, mtime, and byte size) using a single stat and
# readlink pass, stores it in _umbriel_inputs_signature, and returns 0 iff
# every expected output exists and is non-empty and the stamp file matches.
# Usage: inputs_are_fresh <stamp_file> <output>... -- <input>...
inputs_are_fresh() {
    local stamp_file="$1"
    shift

    local -a outputs=() inputs=()
    while [ "$#" -gt 0 ]; do
        if [ "$1" = "--" ]; then
            shift
            break
        fi
        outputs+=("$1")
        shift
    done
    inputs=("$@")

    _umbriel_inputs_signature=""

    local -a existing=() present=()
    local path
    for path in "${inputs[@]}"; do
        if [ -e "$path" ]; then
            existing+=("$path")
            present+=(1)
        else
            present+=(0)
        fi
    done

    local stat_out="" real_out=""
    local -a stat_lines=() real_lines=()
    if [ "${#existing[@]}" -gt 0 ]; then
        stat_out="$(stat -L --printf='%.Y\t%s\n' -- "${existing[@]}" 2>/dev/null)" || return 1
        real_out="$(readlink -f -- "${existing[@]}" 2>/dev/null)" || return 1
        mapfile -t stat_lines <<< "$stat_out"
        mapfile -t real_lines <<< "$real_out"
        if [ "${#stat_lines[@]}" -ne "${#existing[@]}" ] || [ "${#real_lines[@]}" -ne "${#existing[@]}" ]; then
            return 1
        fi
    fi

    local sig="" i idx=0
    for (( i = 0; i < ${#inputs[@]}; i++ )); do
        if [ "${present[$i]}" -eq 1 ]; then
            sig+="${inputs[$i]}"$'\t'"present"$'\t'"${real_lines[$idx]}"$'\t'"${stat_lines[$idx]}"$'\n'
            idx=$(( idx + 1 ))
        else
            sig+="${inputs[$i]}"$'\t'"missing"$'\n'
        fi
    done
    _umbriel_inputs_signature="$sig"

    [ "${#outputs[@]}" -gt 0 ] || return 1
    local out
    for out in "${outputs[@]}"; do
        [ -s "$out" ] || return 1
    done

    [ -r "$stamp_file" ] || return 1
    local cached_sig=""
    IFS= read -r -d '' cached_sig < "$stamp_file" || true
    [ "$cached_sig" = "$_umbriel_inputs_signature" ]
}

# Writes the signature computed by inputs_are_fresh to the stamp file
# atomically. Call only after all expected outputs have been generated.
write_inputs_stamp() {
    local stamp_file="$1"
    [ -n "${_umbriel_inputs_signature:-}" ] || return 0
    local tmp="${stamp_file}.tmp.$$"
    printf '%s' "$_umbriel_inputs_signature" > "$tmp"
    mv -f "$tmp" "$stamp_file"
}

#!/usr/bin/env bash
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
repo_dir="$(dirname "$script_dir")"
src_templates="$repo_dir/modules/desktop/noctalia/templates/umbriel-gtk"

tmp_root="$(mktemp -d)"
trap 'rm -rf "$tmp_root"' EXIT

fail() {
    printf 'FAIL: %s\n' "$*" >&2
    exit 1
}

assert_eq() {
    local expected="$1" actual="$2" msg="$3"
    if [ "$expected" != "$actual" ]; then
        fail "$msg (expected='$expected', actual='$actual')"
    fi
}

assert_contains() {
    local file="$1" pattern="$2" msg="$3"
    if ! grep -qF -- "$pattern" "$file"; then
        fail "$msg (pattern '$pattern' not found in $file)"
    fi
}

mtime_of() {
    stat -c '%Y' "$1"
}

run_hook() {
    local hook="$1"
    XDG_CONFIG_HOME="$cfg" XDG_CACHE_HOME="$cache" bash "$tpl/$hook"
}

cfg="$tmp_root/config"
cache="$tmp_root/cache"
tpl="$cfg/noctalia/templates/umbriel-gtk"
out_dir="$cache/noctalia/umbriel-gtk"

mkdir -p "$cfg/noctalia/templates" "$cfg/umbriel" "$cache"
cp -a "$src_templates" "$tpl"
chmod -R u+w "$tpl"

cat > "$cfg/umbriel/config.toml" <<'EOF'
[appearance]
corner_radius = 10

[appearance.title_bar]
height = 28
button_size = 16
button_gap = 8
button_padding = 8
button_corner_radius = 4
EOF

cat > "$cfg/darklyrc" <<'EOF'
[Common]
CornerRadius=14
ButtonHeight=1
SunkenEffect=true
UseNewCheckBox=true

[Style]
FullOutline=true
MenuItemDrawStrongFocus=true
EOF

gtk4_out="$out_dir/gtk4-input.css"
gtk4_extras="$out_dir/gtk4-extras-input.css"
gtk3_out="$out_dir/gtk3-buttons-input.css"
gtk3_extras="$out_dir/gtk3-extras-input.css"
ff_out="$out_dir/firefox-buttons-input.css"

# 1. Cold generation
assert_eq "$gtk4_out" "$(run_hook gtk4-input.sh)" "gtk4 cold stdout"
assert_eq "$gtk3_out" "$(run_hook gtk3-input.sh)" "gtk3 cold stdout"
assert_eq "$ff_out" "$(run_hook firefox-input.sh)" "firefox cold stdout"

for f in "$gtk4_out" "$gtk4_extras" "$gtk3_out" "$gtk3_extras" "$ff_out" \
    "${gtk4_out}.stamp" "${gtk3_out}.stamp" "${ff_out}.stamp"; do
    [ -s "$f" ] || fail "expected non-empty file after cold run: $f"
done

# 2. Warm-path skip (outputs must not be rewritten)
for f in "$gtk4_out" "$gtk4_extras" "$gtk3_out" "$gtk3_extras" "$ff_out"; do
    touch -d '@1700000000' "$f"
done

assert_eq "$gtk4_out" "$(run_hook gtk4-input.sh)" "gtk4 warm stdout"
assert_eq "$gtk3_out" "$(run_hook gtk3-input.sh)" "gtk3 warm stdout"
assert_eq "$ff_out" "$(run_hook firefox-input.sh)" "firefox warm stdout"

for f in "$gtk4_out" "$gtk4_extras" "$gtk3_out" "$gtk3_extras" "$ff_out"; do
    assert_eq "1700000000" "$(mtime_of "$f")" "warm run should not rewrite $f"
done

# 3. Config edits: umbriel/config.toml triggers all three; darklyrc triggers only gtk4/gtk3
sed -i 's/button_size = 16/button_size = 22/' "$cfg/umbriel/config.toml"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null

for f in "$gtk4_out" "$gtk3_out" "$ff_out"; do
    [ "$(mtime_of "$f")" != "1700000000" ] || fail "umbriel config edit did not regenerate $f"
    assert_contains "$f" "22px" "updated button_size missing in $f"
done

for f in "$gtk4_out" "$gtk4_extras" "$gtk3_out" "$gtk3_extras" "$ff_out"; do
    touch -d '@1700000000' "$f"
done

sed -i 's/CornerRadius=14/CornerRadius=19/' "$cfg/darklyrc"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null

[ "$(mtime_of "$gtk4_out")" != "1700000000" ] || fail "darklyrc edit did not regenerate gtk4"
[ "$(mtime_of "$gtk4_extras")" != "1700000000" ] || fail "darklyrc edit did not regenerate gtk4-extras"
[ "$(mtime_of "$gtk3_out")" != "1700000000" ] || fail "darklyrc edit did not regenerate gtk3"
[ "$(mtime_of "$gtk3_extras")" != "1700000000" ] || fail "darklyrc edit did not regenerate gtk3-extras"
assert_contains "$gtk4_extras" "19px" "updated CornerRadius missing in gtk4-extras"
assert_eq "1700000000" "$(mtime_of "$ff_out")" "darklyrc edit should not regenerate firefox"

# 4. Symlink target swaps (Nix store epoch-1 mtime & identical byte size)
mkdir -p "$tmp_root/store-a" "$tmp_root/store-b"
cat > "$tmp_root/store-a/config.toml" <<'EOF'
[appearance]
corner_radius = 10

[appearance.title_bar]
height = 28
button_size = 16
button_gap = 8
button_padding = 8
button_corner_radius = 4
EOF
cat > "$tmp_root/store-b/config.toml" <<'EOF'
[appearance]
corner_radius = 10

[appearance.title_bar]
height = 28
button_size = 20
button_gap = 8
button_padding = 8
button_corner_radius = 4
EOF
touch -d '@1' "$tmp_root/store-a/config.toml" "$tmp_root/store-b/config.toml"
assert_eq "$(stat -c '%s' "$tmp_root/store-a/config.toml")" \
    "$(stat -c '%s' "$tmp_root/store-b/config.toml")" \
    "store-a and store-b fixture sizes must match"

rm -f "$cfg/umbriel/config.toml"
ln -s "$tmp_root/store-a/config.toml" "$cfg/umbriel/config.toml"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null
assert_contains "$gtk4_out" "16px" "store-a button_size missing in gtk4"
assert_contains "$ff_out" "16px" "store-a button_size missing in firefox"

for f in "$gtk4_out" "$gtk3_out" "$ff_out"; do
    touch -d '@1700000000' "$f"
done

ln -sfn "$tmp_root/store-b/config.toml" "$cfg/umbriel/config.toml"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null

for f in "$gtk4_out" "$gtk3_out" "$ff_out"; do
    [ "$(mtime_of "$f")" != "1700000000" ] || fail "symlink swap did not regenerate $f"
    assert_contains "$f" "20px" "store-b button_size missing in $f"
done

# 5. Missing optional configs and extras templates
rm -f "$cfg/umbriel/config.toml" "$cfg/darklyrc"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null

for f in "$gtk4_out" "$gtk3_out" "$ff_out"; do
    touch -d '@1700000000' "$f"
done
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null
for f in "$gtk4_out" "$gtk3_out" "$ff_out"; do
    assert_eq "1700000000" "$(mtime_of "$f")" "warm run with missing optional configs should skip $f"
done

# Removing extras templates should still succeed and warm-skip without extras outputs
cp "$tpl/gtk4-extras.css" "$tmp_root/gtk4-extras.css.bak"
cp "$tpl/gtk3-extras.css" "$tmp_root/gtk3-extras.css.bak"
rm -f "$tpl/gtk4-extras.css" "$tpl/gtk3-extras.css" "$gtk4_extras" "$gtk3_extras"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
touch -d '@1700000000' "$gtk4_out" "$gtk3_out"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
assert_eq "1700000000" "$(mtime_of "$gtk4_out")" "warm run without gtk4-extras should skip"
assert_eq "1700000000" "$(mtime_of "$gtk3_out")" "warm run without gtk3-extras should skip"

# Restoring extras templates triggers regeneration of extras outputs
mv "$tmp_root/gtk4-extras.css.bak" "$tpl/gtk4-extras.css"
mv "$tmp_root/gtk3-extras.css.bak" "$tpl/gtk3-extras.css"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
[ -s "$gtk4_extras" ] || fail "restoring gtk4-extras.css did not regenerate gtk4-extras-input.css"
[ -s "$gtk3_extras" ] || fail "restoring gtk3-extras.css did not regenerate gtk3-extras-input.css"

# 6. Deleted or empty cache files trigger regeneration
rm -f "$gtk4_out"
run_hook gtk4-input.sh >/dev/null
[ -s "$gtk4_out" ] || fail "deleted gtk4-input.css was not regenerated"

rm -f "$gtk4_extras"
run_hook gtk4-input.sh >/dev/null
[ -s "$gtk4_extras" ] || fail "deleted gtk4-extras-input.css was not regenerated"

: > "$gtk3_out"
run_hook gtk3-input.sh >/dev/null
[ -s "$gtk3_out" ] || fail "empty gtk3-buttons-input.css was not regenerated"

touch -d '@1700000000' "$ff_out"
rm -f "${ff_out}.stamp"
run_hook firefox-input.sh >/dev/null
[ "$(mtime_of "$ff_out")" != "1700000000" ] || fail "deleted stamp file did not regenerate firefox output"
[ -s "${ff_out}.stamp" ] || fail "deleted stamp file was not recreated"

# 7. Template and common.sh edits trigger regeneration
touch -d '@1700000000' "$gtk4_out" "$gtk3_out" "$ff_out"
touch "$tpl/common.sh"
run_hook gtk4-input.sh >/dev/null
run_hook gtk3-input.sh >/dev/null
run_hook firefox-input.sh >/dev/null
for f in "$gtk4_out" "$gtk3_out" "$ff_out"; do
    [ "$(mtime_of "$f")" != "1700000000" ] || fail "common.sh touch did not regenerate $f"
done

printf 'PASS: all umbriel-gtk input hook freshness tests passed\n'

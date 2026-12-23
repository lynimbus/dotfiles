#!/usr/bin/env bash
# Generate a package with nix-init and rewrite it into pkgs/<name>.nix matching
# this repo's conventions (version/hash params, passthru.bump, flattened finalAttrs).
#
# Usage:
#   scripts/scaffold-package.sh https://github.com/owner/repo [version]
set -euo pipefail

# shellcheck source=scripts/lib.sh
source "$(dirname "$0")/lib.sh"

param_lines=()

parse_package_name() {
	local url="$1" name
	name="$(basename "${url%/}")"
	name="${name%.git}"
	name="${name,,}"
	if [[ ! "$name" =~ ^[a-z][a-z0-9_-]*$ ]]; then
		die "no valid attribute name in the URL's last segment: $name (place the file by hand instead)"
	fi
	if [[ -e "pkgs/$name.nix" ]]; then
		die "pkgs/$name.nix already exists, not overwriting"
	fi
	printf '%s\n' "$name"
}

run_nix_init() {
	local url="$1" version="$2" work="$3"
	local -a extra=()
	if [[ -n "$version" ]]; then
		extra+=(-V "$version")
	fi
	# Always pass --headless so non-TTY invocations never hang on interactive prompts.
	if ! nix-init --headless -u "$url" "${extra[@]}" "$work/package.nix"; then
		die "nix-init failed; the directory is kept at $work"
	fi
}

replace_update_script() {
	local pkg="$1"
	sed -i -e 's|^\([[:space:]]*\)updateScript = nix-update-script.*$|\1bump = [ ];|' \
		-e '/nix-update-script/d' "$pkg"
}

extract_version_param() {
	local pkg="$1" ver
	ver="$(sed -n 's/^  version = "\([^"]*\)";$/\1/p' "$pkg")"
	sed -i 's|^  version = "[^"]*";$|  inherit version;|' "$pkg"
	printf '%s\n' "$ver"
}

# Hoist sha256/*Hash literals into function parameters and inherit them in place.
extract_hash_params() {
	local pkg="$1" work="$2" attr value param
	local -A seen=()
	param_lines=()
	while read -r attr value; do
		param="$attr"
		if [[ "$attr" == sha256 ]]; then
			param="hash"
		fi
		if [[ -n "${seen[$param]:-}" ]]; then
			echo "warning: $param appears more than once; only the first became a parameter, merge the rest by hand" >&2
		else
			seen[$param]=1
			param_lines+=("  $param ? \"$value\",")
		fi
		sed -i "s|^\([[:space:]]*\)$attr = \"$value\";|\1inherit $param;|" "$pkg"
	done < <(sed -n 's/^[[:space:]]*\(sha256\|[A-Za-z0-9_-]*[Hh]ash\) = "\(sha256-[^"]*\)";$/\1 \2/p' "$pkg")

	if grep -q '= "sha256-' "$pkg"; then
		echo "some sha256 literal did not become a parameter, fix it by hand:" >&2
		grep -n '= "sha256-' "$pkg" >&2
		echo "the file is kept at $work" >&2
		exit 1
	fi
}

flatten_final_attrs() {
	local pkg="$1" tag_expr bare ident_re="^[a-zA-Z_][a-zA-Z0-9_-]*$"
	sed -i 's/finalAttrs\.version/version/g' "$pkg"
	tag_expr="$(sed -n -e 's/^[[:space:]]*tag = \(.*\);$/\1/p' -e 's/^[[:space:]]*rev = \(.*\);$/\1/p' "$pkg" | head -1)"
	if [[ -n "$tag_expr" ]]; then
		bare="${tag_expr%\"}"
		bare="${bare#\"}"
		if [[ "$bare" =~ $ident_re ]]; then
			bare="\${$bare}"
		fi
		sed -i -e "s|\${finalAttrs\.src\.tag}|$bare|g" \
			-e "s|\${finalAttrs\.src\.rev}|$bare|g" "$pkg"
	fi
	sed -i -e 's/(finalAttrs: {/{/' -e '$s/^})$/}/' "$pkg"
	if grep -q 'finalAttrs' "$pkg"; then
		echo "warning: finalAttrs is still referenced (a rev-shaped tag?), check $pkg by hand" >&2
	fi
}

drop_empty_maintainers() {
	local pkg="$1"
	sed -i -E '/^[[:space:]]*maintainers = (with lib\.maintainers; )?\[ \];$/d' "$pkg"
}

insert_param_block() {
	local pkg="$1" work="$2" name="$3" ver="$4"
	{
		printf '  # The version and every hash below come from the same release tag:\n  # "just bump %s" (nix-update) rewrites these literals together.\n' "$name"
		if [[ -n "$ver" ]]; then
			echo "  version ? \"$ver\","
		fi
		if ((${#param_lines[@]} > 0)); then
			printf '%s\n' "${param_lines[@]}"
		fi
	} >"$work/params"

	awk -v params="$work/params" '
		BEGIN { while ((getline line < params) > 0) block[++count] = line; close(params) }
		/^}:$/ && !inserted { for (idx = 1; idx <= count; idx++) print block[idx]; inserted = 1 }
		{ print }
	' "$pkg" >"$work/styled.nix" && mv -f "$work/styled.nix" "$pkg"
}

finalize_package_file() {
	local pkg="$1" work="$2" name="$3"
	cat -s "$pkg" >"$work/squeezed.nix" && mv -f "$work/squeezed.nix" "$pkg"

	if grep -qE '^  passthru = \{$' "$pkg"; then
		grep -qE '^    bump = \[ \];$' "$pkg" ||
			sed -i -e '0,/^  passthru = {$/s//  passthru = {\n    bump = [ ];/' "$pkg"
	else
		sed -i -e '0,/^  meta = {/s//  passthru.bump = [ ];\n\n  meta = {/' "$pkg"
	fi

	mv -f "$pkg" "pkgs/$name.nix"
	rm -rf "$work"
	nixfmt "pkgs/$name.nix"

	echo
	echo "wrote pkgs/$name.nix; overlay.nix picks it up as it is."
	if grep -q 'description = "";' "pkgs/$name.nix"; then
		echo "warning: meta.description is empty, fill it in."
	fi
	echo "next:"
	echo "  1. fill in the build phases; the skeleton only guarantees that it evaluates"
	echo "  2. nix build .#legacyPackages.x86_64-linux.$name"
	echo "  3. delete passthru.bump = [ ]; if the package does not follow a release"
}

main() {
	cd "$repo_dir" || exit 1

	local url="${1:?usage: scripts/scaffold-package.sh <url> [version]}"
	local version="${2:-}"
	local name work pkg ver

	github_token
	name="$(parse_package_name "$url")"
	work="$(mktemp -d)"
	run_nix_init "$url" "$version" "$work"
	pkg="$work/package.nix"

	replace_update_script "$pkg"
	ver="$(extract_version_param "$pkg")"
	extract_hash_params "$pkg" "$work"
	flatten_final_attrs "$pkg"
	drop_empty_maintainers "$pkg"
	insert_param_block "$pkg" "$work" "$name" "$ver"
	finalize_package_file "$pkg" "$work" "$name"
}

main "$@"

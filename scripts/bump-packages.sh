#!/usr/bin/env bash
# Update packages in pkgs/ that declare passthru.bump (collected into
# legacyPackages.<system>.bumpMatrix) via nix-update --flake.
#
# Custom passthru.bump flags handled before nix-update runs:
#   --bump-maven=<url>        latest stable version from maven-metadata.xml
#   --bump-manifest=<url>     .version from a JSON release manifest
#   --bump-app-manifest=<url> version + build id from a Google app YAML manifest
#
# Usage:
#   scripts/bump-packages.sh              # all packages declaring passthru.bump
#   scripts/bump-packages.sh sing-box alma # selected packages only

# shellcheck source=scripts/lib.sh
source "$(dirname "$0")/lib.sh"

system=x86_64-linux
NET_RETRY_RE='502|503|504|cannot download|failed to retrieve hash|timed out|Failed to connect|Connection reset|curl: \((6|7|22|28|35)\)'
retries=2
retry_delay=30
nix_update_noop_marker='[bump] nix-update probed an unchanged checkout for its old version'

shim_dir=""
nix_update_cmd=()
nix_update_env=()
matrix=""
pkgs=()

# Create nix and git shims so nix-update handles jj-only/colocated checkouts
# without re-fetching unchanged packages and realizes dirty flakes on Nix 2.35+.
setup_shims() {
	local real_nix real_git has_git=0
	shim_dir="$(mktemp -d)" || die "cannot create a temporary directory"
	trap 'rm -rf "$shim_dir"' EXIT

	real_nix="$(command -v nix)" || die "nix is not on PATH"
	{
		printf '#!/usr/bin/env bash\nreal_nix=%q\n' "$real_nix"
		cat <<'EOF'
if [ "${1:-}" = "flake" ] && [ "${2:-}" = "metadata" ]; then
	for arg in "$@"; do
		if [ "$arg" = "--json" ]; then
			"$real_nix" flake prefetch --json . >/dev/null 2>&1 || true
			break
		fi
	done
fi
exec "$real_nix" "$@"
EOF
	} >"$shim_dir/nix" || die "cannot write the nix shim"
	chmod +x "$shim_dir/nix" || die "cannot make the nix shim executable"

	real_git="$(command -v git)" || die "git is not on PATH"
	[ -e "$repo_dir/.git" ] && has_git=1
	{
		printf '#!/usr/bin/env bash\nmarker=%q\nreal_git=%q\nhas_git=%q\n' "$nix_update_noop_marker" "$real_git" "$has_git"
		cat <<'EOF'
for arg in "$@"; do
	if [ "$arg" = "--word-diff=porcelain" ]; then
		if [ "$has_git" = 1 ]; then
			if diff_out="$("$real_git" "$@" 2>/dev/null)" && [ -n "$diff_out" ]; then
				printf '%s\n' "$diff_out"
				exit 0
			fi
		fi
		printf '%s\n' "$marker" >&2
		exit 42
	fi
done
exec "$real_git" "$@"
EOF
	} >"$shim_dir/git" || die "cannot write the git shim"
	chmod +x "$shim_dir/git" || die "cannot make the git shim executable"
}

# Bypass nixpkgs' makeWrapper around nix-update when present so our shim_dir
# stays ahead of the wrapper's nix/bin on PATH.
resolve_nix_update_cmd() {
	local nix_update_bin nix_update_wrapped wrapper_path
	command -v nix-update >/dev/null || die "nix-update is not on PATH (it comes from modules/dev/nix-tools.nix)"

	nix_update_cmd=(nix-update)
	nix_update_bin="$(readlink -f "$(command -v nix-update)")"
	nix_update_wrapped="$(dirname "$nix_update_bin")/.nix-update-wrapped"
	if [ -x "$nix_update_wrapped" ] && grep -q 'exec -a ' "$nix_update_bin"; then
		wrapper_path="$(grep -oE '/nix/store/[^'\'':"]+/bin' "$nix_update_bin" | awk '!seen[$0]++' | paste -sd: -)"
		nix_update_cmd=("$nix_update_wrapped")
		nix_update_env=(env "PYTHONNOUSERSITE=true" "PYTHONUNBUFFERED=1" "PATH=$shim_dir${wrapper_path:+:$wrapper_path}:$PATH")
	else
		nix_update_env=(env "PYTHONUNBUFFERED=1" "PATH=$shim_dir:$PATH")
	fi
}

resolve_target_packages() {
	local -a rolling
	local pkg
	matrix="$(nix eval --json ".#legacyPackages.$system.bumpMatrix")" ||
		die "cannot evaluate .#legacyPackages.$system.bumpMatrix"

	mapfile -t rolling < <(jq -r 'to_entries[] | select(.value != null) | .key' <<<"$matrix")
	((${#rolling[@]})) || die "no package declares passthru.bump"

	pkgs=("$@")
	if ((${#pkgs[@]} == 0)); then
		pkgs=("${rolling[@]}")
	else
		for pkg in "${pkgs[@]}"; do
			printf '%s\n' "${rolling[@]}" | grep -qx -- "$pkg" ||
				die "$pkg does not track a release (no passthru.bump); known: ${rolling[*]}"
		done
	fi
}

# Drop hyphenated prereleases from maven-metadata.xml and pick the highest stable version.
maven_latest_stable() {
	local url="$1" xml version
	xml="$(curl -fsSL --retry 2 --retry-delay 2 "$url")" || return 1
	version="$(
		grep -o '<version>[^<]\+</version>' <<<"$xml" |
			sed -e 's/<[^>]*>//g' |
			grep -E '^[0-9]+(\.[0-9]+)*$' |
			sort -V |
			tail -n 1
	)"
	[ -n "$version" ] || return 1
	printf '%s\n' "$version"
}

manifest_version() {
	local url="$1" json version
	json="$(curl -fsSL --retry 2 --retry-delay 2 "$url")" || return 1
	version="$(jq -r '.version // empty' <<<"$json")"
	[ -n "$version" ] || return 1
	printf '%s\n' "$version"
}

# Print version on line 1 and build id on line 2, requiring the path segment to
# match the top-level version so mid-rollout responses cannot mix uploads.
app_manifest_release() {
	local url="$1" yml version segment build_id
	yml="$(curl -fsSL --retry 2 --retry-delay 2 "$url")" || return 1
	version="$(sed -n 's/^version:[[:space:]]*\([^[:space:]]*\)$/\1/p' <<<"$yml" | head -n 1)"
	[ -n "$version" ] || return 1
	segment="$(tr -s ' \t/' '\n' <<<"$yml" | grep -m 1 -E '^[0-9]+(\.[0-9]+)+-[0-9]+$')" || return 1
	case "$segment" in
	"$version"-*) build_id="${segment#"$version"-}" ;;
	*) return 1 ;;
	esac
	printf '%s\n%s\n' "$version" "$build_id"
}

# Return 0 when dotted numeric version $1 is newer than $2 (ignoring leading v and suffixes).
version_newer() {
	local a="$1" b="$2" i x y
	local -a as bs
	IFS=. read -r -a as <<<"${a#v}"
	IFS=. read -r -a bs <<<"${b#v}"
	for ((i = 0; i < ${#as[@]} || i < ${#bs[@]}; i++)); do
		x="${as[i]:-0}"
		y="${bs[i]:-0}"
		case "$x" in *[!0-9]*) x="${x%%[!0-9]*}" ;; esac
		case "$y" in *[!0-9]*) y="${y%%[!0-9]*}" ;; esac
		x="${x:-0}"
		y="${y:-0}"
		((10#$x > 10#$y)) && return 0
		((10#$x < 10#$y)) && return 1
	done
	return 1
}

# Tee output so progress stays visible while transient network errors can be matched and retried.
retry_on_network_error() {
	local pkg="$1"
	shift
	local log attempt=0 rc
	log="$(mktemp)" || return 1
	while :; do
		attempt=$((attempt + 1))
		"$@" 2>&1 | tee "$log"
		rc=${PIPESTATUS[0]}
		if ((rc == 0)); then
			rm -f "$log"
			return 0
		fi
		if ((attempt > retries)); then
			rm -f "$log"
			return "$rc"
		fi
		if ! grep -qiE -- "$NET_RETRY_RE" "$log"; then
			rm -f "$log"
			return "$rc"
		fi
		echo "[bump] $pkg hit a network error on attempt $attempt of $((retries + 1)); retrying in ${retry_delay}s" >&2
		sleep "$retry_delay"
	done
}

nix_update() {
	local pkg="$1" log rc
	shift
	log="$(mktemp)" || return 1
	"${nix_update_env[@]}" "${nix_update_cmd[@]}" --flake "legacyPackages.$system.$pkg" "$@" 2>&1 |
		awk -v marker="$nix_update_noop_marker" -v logfile="$log" '
			BEGIN { suppressed = 0 }
			{
				print $0 > logfile
				fflush(logfile)
				if (!suppressed) {
					if (index($0, marker) > 0) {
						suppressed = 1
					} else {
						print $0
						fflush()
					}
				}
			}
		'
	rc=${PIPESTATUS[0]}
	if ((rc == 0)); then
		rm -f "$log"
		return 0
	fi
	if grep -qF -- "$nix_update_noop_marker" "$log"; then
		rm -f "$log"
		echo "[bump] $pkg: already current" >&2
		return 0
	fi
	if grep -q 'VersionError: Please specify the version' "$log"; then
		echo "[bump] $pkg: nix-update cannot enumerate this package's releases; declare a version index in passthru.bump (--bump-maven=, --bump-manifest= or --bump-app-manifest=)" >&2
	fi
	rm -f "$log"
	return "$rc"
}

# Resolve any --bump-* version index inside retry_on_network_error, then run nix_update.
bump_package() {
	local pkg="$1"
	shift
	local arg maven_url="" manifest="" app_manifest="" version="" build_id="" out current
	local -a pass=()
	for arg in "$@"; do
		case "$arg" in
		--bump-maven=*) maven_url="${arg#--bump-maven=}" ;;
		--bump-manifest=*) manifest="${arg#--bump-manifest=}" ;;
		--bump-app-manifest=*) app_manifest="${arg#--bump-app-manifest=}" ;;
		*) pass+=("$arg") ;;
		esac
	done

	if [ -n "$manifest" ]; then
		if ! version="$(manifest_version "$manifest")"; then
			echo "[bump] $pkg: cannot read the version manifest $manifest" >&2
			return 1
		fi
		echo "[bump] $pkg: $manifest publishes $version" >&2
	elif [ -n "$app_manifest" ]; then
		if ! out="$(app_manifest_release "$app_manifest")"; then
			echo "[bump] $pkg: cannot read the app manifest $app_manifest" >&2
			return 1
		fi
		{
			IFS= read -r version
			IFS= read -r build_id
		} <<<"$out"
		echo "[bump] $pkg: $app_manifest publishes $version-$build_id" >&2
	elif [ -n "$maven_url" ]; then
		if ! version="$(maven_latest_stable "$maven_url")"; then
			echo "[bump] $pkg: cannot read the version index $maven_url" >&2
			return 1
		fi
		echo "[bump] $pkg: $maven_url publishes $version" >&2
	fi

	# Skip downgrades and already-current indexed packages before invoking nix-update.
	if [ -n "$version" ]; then
		current="$(nix eval --raw ".#legacyPackages.$system.$pkg.version")" || return 1
		if ! version_newer "$version" "$current"; then
			echo "[bump] $pkg: at $current, not older than $version" >&2
			return 0
		fi
		pass+=("--version=$version")
	fi

	# Write build id before nix-update fetches the versioned asset URL.
	if [ -n "$build_id" ]; then
		write_build_id "$pkg" "$build_id" || return 1
	fi

	if ! nix_update "$pkg" "${pass[@]}"; then
		return 1
	fi
}

write_build_id() {
	local pkg="$1" new="$2" file old
	file="$(package_file "$pkg")" || return 1
	old="$(nix eval --raw ".#legacyPackages.$system.$pkg.passthru.buildId")" || return 1
	[ "$old" != "$new" ] || return 0
	if ! grep -qF -- "$old" "$file"; then
		echo "[bump] $pkg: $file carries no build id $old" >&2
		return 1
	fi
	OLD="$old" NEW="$new" perl -pi -e 's/\Q$ENV{OLD}\E/$ENV{NEW}/g' "$file"
	echo "[bump] $pkg: build id -> $new" >&2
}

package_file() {
	local pkg="$1" file store
	file="$(nix eval --raw ".#legacyPackages.$system.$pkg.meta.position")" || return 1
	file="${file%:*}"
	store="$(nix flake metadata --json | jq -r .path)" || return 1
	file="$repo_dir/${file#"$store"/}"
	[ -f "$file" ] || { echo "[bump] $pkg: $file is not in the checkout" >&2; return 1; }
	printf '%s\n' "$file"
}

pkgs_checksum() {
	find pkgs -maxdepth 1 -type f -name '*.nix' -print0 |
		sort -z |
		xargs -0 cat |
		sha256sum
}

main() {
	cd "$repo_dir" || exit 1
	github_token
	setup_shims
	resolve_nix_update_cmd
	resolve_target_packages "$@"

	local pkg arg before
	local -a args fail=()
	for pkg in "${pkgs[@]}"; do
		args=()
		while IFS= read -r arg; do
			args+=("$arg")
		done < <(jq -r --arg p "$pkg" '.[$p][]' <<<"$matrix")

		before="$(pkgs_checksum)"
		if retry_on_network_error "$pkg" bump_package "$pkg" "${args[@]}"; then
			echo "[bump] $pkg ok"
		else
			fail+=("$pkg")
			if [ "$(pkgs_checksum)" = "$before" ]; then
				echo "[bump] $pkg failed before writing any package file; nothing to restore" >&2
			else
				echo "[bump] $pkg failed after writing a package file; check 'jj diff' and restore only that file before retrying" >&2
			fi
		fi
	done

	if ((${#fail[@]})); then
		echo "[bump] failed: ${fail[*]}" >&2
		exit 1
	fi
	echo "[bump] all ${#pkgs[@]} package(s) updated"
}

main "$@"

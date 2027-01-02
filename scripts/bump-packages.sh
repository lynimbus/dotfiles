#!/usr/bin/env bash
# Move the rolling packages in pkgs/ to their latest upstream releases.
#
# Two updaters share this single entry point:
#
#   1. nvfetcher (pkgs/nvfetcher.toml -> pkgs/_sources/generated.{nix,json})
#      Manages prebuilt binaries, AppImages, git-HEAD packages, and custom
#      manifests (e.g. antigravity-hub, browseros-neo, proton-wineland-bin,
#      paseo, sing-box, radmin-vpn-linux, oopz, blackhole, antigravity-cli).
#      Runs serially per package with -f '^<pkg>$', passes GITHUB_TOKEN via a
#      temporary keyfile and environment, and runs `nix build --no-link .#<pkg>`
#      whenever a package's generated entry changes.
#
#   2. nix-update (legacyPackages.<system>.<attr>)
#      Manages the remaining packages that declare passthru.bump (e.g. Go
#      source builds with vendorHash: mygo, kero, mayoi, mygo-music).
#
# Usage:
#   scripts/bump-packages.sh                # every rolling package
#   scripts/bump-packages.sh sing-box mygo  # just those
#
# Every package runs with a pre-bump snapshot (pkgs/_sources/generated.{nix,json}
# for nvfetcher packages, or the resolved pkgs/<name>.nix for nix-update
# packages). A failure or INT/TERM rolls back only the in-flight package so
# earlier successful bumps in the same batch remain intact.
set -euo pipefail

# shellcheck source=scripts/lib.sh
source "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

system=x86_64-linux
NET_RETRY_RE='502|503|504|cannot download|failed to retrieve hash|timed out|Failed to connect|Connection reset|curl: \((6|7|22|28|35)\)'
retries="${BUMP_RETRIES:-2}"
retry_delay="${BUMP_RETRY_DELAY:-30}"
nix_update_noop_marker='[bump] nix-update probed an unchanged checkout for its old version'

nvfetcher_toml="pkgs/nvfetcher.toml"
nvfetcher_out="pkgs/_sources"
nvfetcher_nix="$nvfetcher_out/generated.nix"
nvfetcher_json="$nvfetcher_out/generated.json"

shim_dir=""
active_pkg=""
active_kind=""
active_file=""
active_snapshot=""
active_nv_nix_snap=""
active_nv_nix_existed=0
active_nv_json_snap=""
active_nv_json_existed=0
nvfetcher_keyfile=""
nix_update_cmd=(nix-update)
nix_update_env=()
matrix=""

cleanup() {
	if [ -n "${shim_dir:-}" ]; then
		rm -rf -- "$shim_dir"
	fi
}

clear_active_snapshot() {
	if [ -n "${active_snapshot:-}" ]; then
		rm -f -- "$active_snapshot"
	fi
	if [ -n "${active_nv_nix_snap:-}" ]; then
		rm -f -- "$active_nv_nix_snap"
	fi
	if [ -n "${active_nv_json_snap:-}" ]; then
		rm -f -- "$active_nv_json_snap"
	fi
	active_pkg=""
	active_kind=""
	active_file=""
	active_snapshot=""
	active_nv_nix_snap=""
	active_nv_nix_existed=0
	active_nv_json_snap=""
	active_nv_json_existed=0
}

restore_nvfetcher_snapshots() {
	local p="$1" changed=0
	if ((active_nv_nix_existed)); then
		if [ -f "$active_nv_nix_snap" ] && { [ ! -f "$nvfetcher_nix" ] || ! cmp -s -- "$active_nv_nix_snap" "$nvfetcher_nix"; }; then
			cp -p -- "$active_nv_nix_snap" "$nvfetcher_nix" 2>/dev/null || return 1
			changed=1
		fi
	elif [ -e "$nvfetcher_nix" ]; then
		rm -f -- "$nvfetcher_nix"
		changed=1
	fi

	if ((active_nv_json_existed)); then
		if [ -f "$active_nv_json_snap" ] && { [ ! -f "$nvfetcher_json" ] || ! cmp -s -- "$active_nv_json_snap" "$nvfetcher_json"; }; then
			cp -p -- "$active_nv_json_snap" "$nvfetcher_json" 2>/dev/null || return 1
			changed=1
		fi
	elif [ -e "$nvfetcher_json" ]; then
		rm -f -- "$nvfetcher_json"
		changed=1
	fi

	if ((changed)); then
		echo "[bump] $p failed; rolled back $nvfetcher_out/generated.{nix,json}" >&2
	else
		echo "[bump] $p failed before modifying $nvfetcher_out/generated.{nix,json}; nothing to restore" >&2
	fi
}

on_signal() {
	local sig="$1"
	if [ "$active_kind" = "nvfetcher" ]; then
		local restored=0
		if ((active_nv_nix_existed)) && [ -f "$active_nv_nix_snap" ] && ! cmp -s -- "$active_nv_nix_snap" "$nvfetcher_nix" 2>/dev/null; then
			cp -p -- "$active_nv_nix_snap" "$nvfetcher_nix" 2>/dev/null || true
			restored=1
		elif ((!active_nv_nix_existed)) && [ -e "$nvfetcher_nix" ]; then
			rm -f -- "$nvfetcher_nix"
			restored=1
		fi
		if ((active_nv_json_existed)) && [ -f "$active_nv_json_snap" ] && ! cmp -s -- "$active_nv_json_snap" "$nvfetcher_json" 2>/dev/null; then
			cp -p -- "$active_nv_json_snap" "$nvfetcher_json" 2>/dev/null || true
			restored=1
		elif ((!active_nv_json_existed)) && [ -e "$nvfetcher_json" ]; then
			rm -f -- "$nvfetcher_json"
			restored=1
		fi
		if ((restored)); then
			echo "[bump] $active_pkg interrupted ($sig); rolled back $nvfetcher_out/generated.{nix,json}" >&2
		fi
	elif [ -n "${active_file:-}" ] && [ -n "${active_snapshot:-}" ] && [ -f "$active_snapshot" ]; then
		if ! cmp -s -- "$active_snapshot" "$active_file"; then
			cp -p -- "$active_snapshot" "$active_file" 2>/dev/null || true
			echo "[bump] $active_pkg interrupted ($sig); rolled back ${active_file#"$repo_dir/"}" >&2
		fi
	fi
	clear_active_snapshot
	cleanup
	trap - "$sig" EXIT
	kill -s "$sig" "$$" 2>/dev/null || exit 130
}

init_shim_dir() {
	if [ -z "${shim_dir:-}" ]; then
		shim_dir="$(mktemp -d)" || die "cannot create a temporary directory"
		trap 'cleanup' EXIT
		trap 'on_signal INT' INT
		trap 'on_signal TERM' TERM
	fi
}

# Prepare a temporary TOML keyfile so nvfetcher/nvchecker authenticates to the
# GitHub API instead of hitting the anonymous 60 req/hr limit.
setup_nvfetcher_keyfile() {
	local token="${GITHUB_TOKEN:-}" escaped
	nvfetcher_keyfile=""
	[ -n "$token" ] || return 0
	init_shim_dir
	nvfetcher_keyfile="$shim_dir/nvfetcher-keyfile.toml"
	escaped="${token//\\/\\\\}"
	escaped="${escaped//\"/\\\"}"
	(
		umask 077
		printf '[keys]\ngithub = "%s"\n' "$escaped" >"$nvfetcher_keyfile"
	) || die "cannot write nvfetcher keyfile"
}

# nix-update relies on two assumptions that break in this repo:
#
#   1. In a jj-only checkout (no .git), nix-update asks git for the old version
#      string whenever the version it found equals the pin (update.py:
#      update_version -> git.old_version_from_git). That `git diff` exits 129
#      and kills the run for every already-current package. Even in a colocated
#      jj/git checkout, letting an empty `git diff` succeed with exit 0 causes
#      nix-update to fall through to replace_version. Intercept
#      `--word-diff=porcelain`: delegate to real git only when the target file
#      actually has an uncommitted diff; otherwise emit a marker and exit 42 so
#      nix_update treats it as current.
#   2. nix-update calls `nix flake metadata --json` to copy the local flake into
#      /nix/store before passing that store path to `nix-instantiate` via
#      `builtins.getFlake`. With Nix 2.35's fetch-tree on a colocated git
#      checkout, `nix flake metadata --json` computes `/nix/store/...-source`
#      lazily without realizing it on disk, so `nix-instantiate` fails with
#      "No such file or directory". Shimming `nix` to run `nix flake prefetch
#      --json .` only when `.path` does not already exist realizes changed
#      trees without re-hashing unchanged ones.
#
# nixpkgs wraps nix-update with makeWrapper, which prepends its own nix/bin to
# PATH and would shadow our nix shim. When `.nix-update-wrapped` sits beside the
# resolved binary, invoke it directly with our shim dir ahead of the wrapper's
# PATH entries.
setup_nix_update_shims() {
	local real_nix real_git has_git nix_update_bin nix_update_wrapped wrapper_path

	init_shim_dir

	real_nix="$(command -v nix)" || die "nix is not on PATH"
	{
		printf '#!%s\nset -euo pipefail\nreal_nix=%q\n' "${BASH:-/usr/bin/env bash}" "$real_nix"
		cat <<'EOF'
if [ "${1:-}" = "flake" ] && [ "${2:-}" = "metadata" ]; then
	is_json=0
	for arg in "$@"; do
		if [ "$arg" = "--json" ]; then
			is_json=1
			break
		fi
	done
	if [ "$is_json" = 1 ]; then
		rc=0
		out="$("$real_nix" "$@")" || rc=$?
		if ((rc != 0)); then
			exit "$rc"
		fi
		path="$(jq -r '.path // empty' <<<"$out" 2>/dev/null || true)"
		if [ -n "$path" ] && [ ! -e "$path" ]; then
			"$real_nix" flake prefetch --json . >/dev/null
		fi
		printf '%s\n' "$out"
		exit 0
	fi
fi
exec "$real_nix" "$@"
EOF
	} >"$shim_dir/nix" || die "cannot write the nix shim"
	chmod +x "$shim_dir/nix" || die "cannot make the nix shim executable"

	real_git="$(command -v git)" || die "git is not on PATH"
	has_git=0
	if [ -e "$repo_dir/.git" ]; then
		has_git=1
	fi
	{
		printf '#!%s\nmarker=%q\nreal_git=%q\nhas_git=%q\n' "${BASH:-/usr/bin/env bash}" "$nix_update_noop_marker" "$real_git" "$has_git"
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

	command -v nix-update >/dev/null || die "nix-update is not on PATH (it comes from modules/dev/nix-tools.nix)"

	nix_update_cmd=(nix-update)
	nix_update_bin="$(readlink -f "$(command -v nix-update)")"
	nix_update_wrapped="$(dirname "$nix_update_bin")/.nix-update-wrapped"
	if [ -x "$nix_update_wrapped" ] && grep -q 'exec -a ' "$nix_update_bin"; then
		wrapper_path="$(grep -oE '/nix/store/[^'\'':"]+/bin' "$nix_update_bin" | awk '!seen[$0]++' | paste -sd: - || true)"
		nix_update_cmd=("$nix_update_wrapped")
		nix_update_env=(env "PYTHONNOUSERSITE=true" "PYTHONUNBUFFERED=1" "PATH=$shim_dir${wrapper_path:+:$wrapper_path}:$PATH")
	else
		nix_update_env=(env "PYTHONUNBUFFERED=1" "PATH=$shim_dir:$PATH")
	fi
}

# stdout and stderr are teed to a per-package log, so the terminal keeps showing
# progress and transient network failures can still be classified and retried.
run_with_retry() {
	local p="$1"
	shift
	local log attempt=0 rc
	log="$(mktemp)" || return 1
	while :; do
		attempt=$((attempt + 1))
		rc=0
		"$@" 2>&1 | tee "$log" || rc=${PIPESTATUS[0]}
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
		echo "[bump] $p hit a network error on attempt $attempt of $((retries + 1)); retrying in ${retry_delay}s" >&2
		sleep "$retry_delay"
	done
}

# Runs nix-update with the git shim on PATH.
nix_update() {
	local p="$1" log rc
	shift
	log="$(mktemp)" || return 1
	rc=0
	"${nix_update_env[@]}" "${nix_update_cmd[@]}" --flake "legacyPackages.$system.$p" "$@" 2>&1 |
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
		' || rc=${PIPESTATUS[0]}
	if ((rc == 0)); then
		rm -f "$log"
		return 0
	fi
	if grep -qF -- "$nix_update_noop_marker" "$log"; then
		rm -f "$log"
		echo "[bump] $p: already current" >&2
		return 0
	fi
	rm -f "$log"
	return "$rc"
}

regex_escape() {
	printf '%s' "$1" | sed 's/[][\.^$*+?(){}|]/\\&/g'
}

nvfetcher_entry_json() {
	local p="$1"
	if [ -f "$nvfetcher_json" ]; then
		jq -c --arg p "$p" '.[$p] // null' "$nvfetcher_json"
	else
		printf 'null\n'
	fi
}

bump_nvfetcher_pkg() {
	local p="$1" before_entry after_entry escaped_p rc=0
	local -a nv_args=(-c "$nvfetcher_toml" -o "$nvfetcher_out")

	init_shim_dir
	active_pkg="$p"
	active_kind="nvfetcher"
	active_nv_nix_existed=0
	active_nv_json_existed=0
	active_nv_nix_snap="$shim_dir/$p.generated.nix.snapshot"
	active_nv_json_snap="$shim_dir/$p.generated.json.snapshot"

	if [ -f "$nvfetcher_nix" ]; then
		cp -p -- "$nvfetcher_nix" "$active_nv_nix_snap" || die "cannot snapshot $nvfetcher_nix"
		active_nv_nix_existed=1
	fi
	if [ -f "$nvfetcher_json" ]; then
		cp -p -- "$nvfetcher_json" "$active_nv_json_snap" || die "cannot snapshot $nvfetcher_json"
		active_nv_json_existed=1
	fi

	before_entry="$(nvfetcher_entry_json "$p")"
	escaped_p="$(regex_escape "$p")"
	nv_args+=(-f "^${escaped_p}$")
	if [ -n "$nvfetcher_keyfile" ]; then
		nv_args+=(-k "$nvfetcher_keyfile")
	fi

	if ! run_with_retry "$p" nvfetcher "${nv_args[@]}"; then
		restore_nvfetcher_snapshots "$p" || true
		clear_active_snapshot
		return 1
	fi

	after_entry="$(nvfetcher_entry_json "$p")"
	if [ "$before_entry" = "$after_entry" ]; then
		echo "[bump] $p: already current" >&2
		echo "[bump] $p ok"
		clear_active_snapshot
		return 0
	fi

	if [ "$after_entry" = "null" ]; then
		echo "[bump] $p: missing from $nvfetcher_json after nvfetcher run" >&2
		restore_nvfetcher_snapshots "$p" || true
		clear_active_snapshot
		return 1
	fi

	echo "[bump] $p: building .#$p to verify updated source" >&2
	run_with_retry "$p" nix build --no-link ".#$p" || rc=$?
	if ((rc != 0)); then
		restore_nvfetcher_snapshots "$p" || true
		clear_active_snapshot
		return "$rc"
	fi

	echo "[bump] $p ok"
	clear_active_snapshot
	return 0
}

# The file a package was defined in, as a path in the checkout, read from
# bumpMatrix (which already stripped the store prefix and line number from
# meta.position).
package_file() {
	local p="$1" rel file
	rel="$(jq -r --arg p "$p" '.[$p].file // empty' <<<"$matrix")"
	if [ -z "$rel" ]; then
		echo "[bump] $p: missing meta.position in bumpMatrix" >&2
		return 1
	fi
	file="$repo_dir/$rel"
	[ -f "$file" ] || {
		echo "[bump] $p: $file is not in the checkout" >&2
		return 1
	}
	printf '%s\n' "$file"
}

pkgs_checksum() {
	find pkgs -maxdepth 1 -type f -name '*.nix' -print0 |
		sort -z |
		xargs -0 cat |
		sha256sum
}

file_checksum() {
	local p="$1" rel
	rel="$(jq -r --arg p "$p" '.[$p].file // empty' <<<"$matrix")"
	if [ -n "$rel" ] && [ -f "$repo_dir/$rel" ]; then
		sha256sum "$repo_dir/$rel" | awk '{print $1}'
	else
		pkgs_checksum | awk '{print $1}'
	fi
}

restore_snapshot() {
	local p="$1" file="$2" snap="$3"
	[ -n "$file" ] && [ -n "$snap" ] && [ -f "$snap" ] || return 1
	if cmp -s -- "$snap" "$file"; then
		echo "[bump] $p failed before modifying ${file#"$repo_dir/"}; nothing to restore" >&2
	else
		if ! cp -p -- "$snap" "$file"; then
			echo "[bump] $p: failed to restore ${file#"$repo_dir/"} from snapshot" >&2
			return 1
		fi
		echo "[bump] $p failed; rolled back ${file#"$repo_dir/"}" >&2
	fi
}

handle_package_failure() {
	local p="$1" file="$2" snap="$3" before="$4"
	if [ -n "$snap" ] && [ -f "$snap" ]; then
		restore_snapshot "$p" "$file" "$snap"
	elif [ "$(file_checksum "$p")" = "$before" ]; then
		echo "[bump] $p failed before writing any package file; nothing to restore" >&2
	else
		echo "[bump] $p failed after writing a package file; check 'jj diff' and restore only that file before retrying" >&2
	fi
}

read_nvfetcher_names() {
	if [ -f "$nvfetcher_toml" ]; then
		nix eval --impure --json --expr "builtins.attrNames (builtins.fromTOML (builtins.readFile \"$repo_dir/$nvfetcher_toml\"))" ||
			die "cannot parse $nvfetcher_toml"
	else
		printf '[]\n'
	fi
}

main() {
	cd "$repo_dir" || exit 1
	github_token
	init_shim_dir

	matrix="$(nix eval --json ".#legacyPackages.$system.bumpMatrix")" ||
		die "cannot evaluate .#legacyPackages.$system.bumpMatrix"

	local nv_names_json
	nv_names_json="$(read_nvfetcher_names)"

	local -a nv_all=() nu_all=() nv_pkgs=() nu_pkgs=() fail=() pass=()
	mapfile -t nv_all < <(jq -r '.[]' <<<"$nv_names_json" | sort -u)
	mapfile -t nu_all < <(jq -r 'to_entries[] | select(.value != null) | .key' <<<"$matrix" | sort -u)

	if ((${#nv_all[@]} == 0 && ${#nu_all[@]} == 0)); then
		die "no package declared in $nvfetcher_toml or passthru.bump"
	fi

	local -A is_nv=() is_nu=() seen_pkg=()
	local p
	for p in "${nv_all[@]}"; do
		[ -n "$p" ] && is_nv["$p"]=1
	done
	for p in "${nu_all[@]}"; do
		[ -n "$p" ] && is_nu["$p"]=1
	done

	if (($# == 0)); then
		nv_pkgs=("${nv_all[@]}")
		nu_pkgs=("${nu_all[@]}")
	else
		for p in "$@"; do
			if [ -n "${is_nv[$p]:-}" ] && [ -n "${is_nu[$p]:-}" ]; then
				die "$p is declared in both $nvfetcher_toml and passthru.bump"
			elif [ -n "${is_nv[$p]:-}" ]; then
				[ -n "${seen_pkg[$p]:-}" ] && continue
				seen_pkg["$p"]=1
				nv_pkgs+=("$p")
			elif [ -n "${is_nu[$p]:-}" ]; then
				[ -n "${seen_pkg[$p]:-}" ] && continue
				seen_pkg["$p"]=1
				nu_pkgs+=("$p")
			else
				die "$p does not track a release (not in $nvfetcher_toml or passthru.bump); known nvfetcher: ${nv_all[*]:-none}; known nix-update: ${nu_all[*]:-none}"
			fi
		done
	fi

	local total=$((${#nv_pkgs[@]} + ${#nu_pkgs[@]}))

	# 1. Run nvfetcher packages serially.
	if ((${#nv_pkgs[@]} > 0)); then
		command -v nvfetcher >/dev/null || die "nvfetcher is not on PATH (it comes from modules/dev/nix-tools.nix)"
		setup_nvfetcher_keyfile
		for p in "${nv_pkgs[@]}"; do
			if ! bump_nvfetcher_pkg "$p"; then
				fail+=("$p")
			fi
		done
	fi

	# 2. Run remaining nix-update packages serially.
	if ((${#nu_pkgs[@]} > 0)); then
		setup_nix_update_shims
		local arg pkg_file snapshot before bump_rc
		for p in "${nu_pkgs[@]}"; do
			pass=()
			while IFS= read -r arg; do
				pass+=("$arg")
			done < <(jq -r --arg p "$p" '.[$p].flags[]' <<<"$matrix")

			pkg_file=""
			snapshot=""
			before=""
			active_kind="nix-update"
			if pkg_file="$(package_file "$p" 2>/dev/null)"; then
				snapshot="$shim_dir/$p.snapshot"
				cp -p -- "$pkg_file" "$snapshot" || die "cannot snapshot $pkg_file"
				active_pkg="$p"
				active_file="$pkg_file"
				active_snapshot="$snapshot"
			else
				before="$(file_checksum "$p")"
			fi

			bump_rc=0
			run_with_retry "$p" nix_update "$p" "${pass[@]}" || bump_rc=$?

			if ((bump_rc == 0)); then
				echo "[bump] $p ok"
			else
				fail+=("$p")
				handle_package_failure "$p" "$pkg_file" "$snapshot" "$before"
			fi
			clear_active_snapshot
		done
	fi

	if ((${#fail[@]})); then
		echo "[bump] failed: ${fail[*]}" >&2
		exit 1
	fi
	echo "[bump] all $total package(s) updated"
}

if [[ "${BASH_SOURCE[0]}" == "$0" ]]; then
	main "$@"
fi

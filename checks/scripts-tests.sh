#!/usr/bin/env bash
set -euo pipefail

repo_src="${1:-$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)}"

work_dir="$(mktemp -d)"
trap 'rm -rf -- "$work_dir"' EXIT

failures=0

pass() {
	printf 'PASS: %s\n' "$1"
}

fail() {
	printf 'FAIL: %s\n' "$1" >&2
	failures=$((failures + 1))
}

assert_eq() {
	local actual="$1" expected="$2" msg="$3"
	if [ "$actual" = "$expected" ]; then
		pass "$msg"
	else
		fail "$msg (expected '$expected', got '$actual')"
	fi
}

assert_contains() {
	local haystack="$1" needle="$2" msg="$3"
	if grep -qF -- "$needle" <<<"$haystack"; then
		pass "$msg"
	else
		fail "$msg (expected output to contain '$needle')"
	fi
}

# ---------------------------------------------------------------------------
# 1. Unit tests via sourcing scripts/bump-packages.sh (verifies BASH_SOURCE guard)
# ---------------------------------------------------------------------------

if (
	# shellcheck source=/dev/null
	source "$repo_src/scripts/bump-packages.sh"

	[ "$(regex_escape "foo.bar+baz")" = 'foo\.bar\+baz' ] || exit 10

	# NET_RETRY_RE retry behavior via run_with_retry
	# shellcheck disable=SC2034 # read by sourced run_with_retry
	retries=2
	# shellcheck disable=SC2034 # read by sourced run_with_retry
	retry_delay=0
	count_file="$work_dir/retry-count"

	# Transient network errors retry and succeed on attempt 3
	printf '0\n' >"$count_file"
	# shellcheck disable=SC2317,SC2329 # invoked indirectly via run_with_retry
	flaky_net() {
		local n
		n="$(cat "$count_file")"
		n=$((n + 1))
		printf '%s\n' "$n" >"$count_file"
		case "$n" in
		1)
			echo "error: 504 Gateway Timeout" >&2
			return 1
			;;
		2)
			echo "curl: (35) OpenSSL SSL_connect: unexpected eof" >&2
			return 1
			;;
		3)
			return 0
			;;
		esac
	}
	run_with_retry "flaky-pkg" flaky_net >/dev/null 2>&1 || exit 50
	[ "$(cat "$count_file")" = "3" ] || exit 51

	# Deterministic error does NOT retry
	printf '0\n' >"$count_file"
	# shellcheck disable=SC2317,SC2329 # invoked indirectly via run_with_retry
	deterministic_err() {
		local n
		n="$(cat "$count_file")"
		n=$((n + 1))
		printf '%s\n' "$n" >"$count_file"
		echo "VersionError: Please specify the version" >&2
		return 1
	}
	! run_with_retry "det-pkg" deterministic_err >/dev/null 2>&1 || exit 52
	[ "$(cat "$count_file")" = "1" ] || exit 53

	# Persistent transient error stops after retries + 1 attempts
	printf '0\n' >"$count_file"
	# shellcheck disable=SC2317,SC2329 # invoked indirectly via run_with_retry
	always_503() {
		local n
		n="$(cat "$count_file")"
		n=$((n + 1))
		printf '%s\n' "$n" >"$count_file"
		echo "HTTP 503 Service Unavailable" >&2
		return 1
	}
	! run_with_retry "down-pkg" always_503 >/dev/null 2>&1 || exit 54
	[ "$(cat "$count_file")" = "3" ] || exit 55
); then
	pass "unit tests (BASH_SOURCE guard, regex_escape, NET_RETRY_RE)"
else
	fail "unit tests failed (exit $?)"
fi

# ---------------------------------------------------------------------------
# Helper to scaffold an isolated fake repo for end-to-end tests
# ---------------------------------------------------------------------------

make_fake_repo() {
	local dir="$1"
	mkdir -p "$dir/scripts" "$dir/pkgs/_sources" "$dir/bin"
	install -m 644 "$repo_src/scripts/lib.sh" "$dir/scripts/lib.sh"
	install -m 755 "$repo_src/scripts/bump-packages.sh" "$dir/scripts/bump-packages.sh"

	# Stub git (not a git checkout unless caller creates .git)
	cat >"$dir/bin/git" <<'EOF'
#!/usr/bin/env bash
echo "fatal: not a git repository" >&2
exit 129
EOF
	chmod +x "$dir/bin/git"
	sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$dir/bin/git"
}

# ---------------------------------------------------------------------------
# 2. Combined nvfetcher + nix-update run with keyfile & build check
# ---------------------------------------------------------------------------

combo_repo="$work_dir/combo"
make_fake_repo "$combo_repo"

cat >"$combo_repo/pkgs/nvfetcher.toml" <<'EOF'
[sing-box]
src.github = "SagerNet/sing-box"
fetch.url = "https://example.test/sing-box-$ver.tar.gz"
EOF

cat >"$combo_repo/pkgs/_sources/generated.nix" <<'EOF'
{ fetchurl }: { sing-box = { version = "1.15.0-beta.8"; }; }
EOF

cat >"$combo_repo/pkgs/_sources/generated.json" <<'EOF'
{"sing-box":{"version":"1.15.0-beta.8"}}
EOF

cat >"$combo_repo/pkgs/mygo.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

nix_build_log="$combo_repo/nix-build.log"
cat >"$combo_repo/bin/nix" <<EOF
#!/usr/bin/env bash
if [ "\${1:-}" = "eval" ] && [[ "\$*" == *"bumpMatrix"* ]]; then
	cat <<'JSON'
{
  "sing-box": null,
  "mygo": {
    "flags": ["--version=unstable", "--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": "pkgs/mygo.nix"
  }
}
JSON
	exit 0
fi
if [ "\${1:-}" = "eval" ] && [[ "\$*" == *"nvfetcher.toml"* ]]; then
	printf '["sing-box"]\n'
	exit 0
fi
if [ "\${1:-}" = "build" ]; then
	printf '%s\n' "\$*" >>"$nix_build_log"
	exit 0
fi
exit 0
EOF
chmod +x "$combo_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$combo_repo/bin/nix"

nv_keyfile_log="$combo_repo/nvfetcher-keyfile.log"
cat >"$combo_repo/bin/nvfetcher" <<EOF
#!/usr/bin/env bash
set -euo pipefail
keyfile=""
while [ \$# -gt 0 ]; do
	if [ "\$1" = "-k" ]; then
		keyfile="\$2"
		shift 2
		continue
	fi
	shift
done
[ -n "\$keyfile" ] && [ -f "\$keyfile" ]
cat "\$keyfile" >"$nv_keyfile_log"
printf '{"sing-box":{"version":"1.15.0-beta.9"}}\n' >pkgs/_sources/generated.json
printf '{ fetchurl }: { sing-box = { version = "1.15.0-beta.9"; }; }\n' >pkgs/_sources/generated.nix
EOF
chmod +x "$combo_repo/bin/nvfetcher"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$combo_repo/bin/nvfetcher"

cat >"$combo_repo/bin/nix-update" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
perl -pi -e 's/1\.0\.0/1.0.1/g' pkgs/mygo.nix
EOF
chmod +x "$combo_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$combo_repo/bin/nix-update"

combo_out="$(PATH="$combo_repo/bin:$PATH" GITHUB_TOKEN="test-tok" BUMP_RETRY_DELAY=0 bash "$combo_repo/scripts/bump-packages.sh" 2>&1)" && combo_rc=0 || combo_rc=$?
assert_eq "$combo_rc" "0" "combined nvfetcher + nix-update batch exits 0"
assert_contains "$(cat "$nv_keyfile_log")" 'github = "test-tok"' "nvfetcher receives temporary keyfile with GITHUB_TOKEN"
assert_contains "$(cat "$nix_build_log")" "build --no-link .#sing-box" "updated nvfetcher package triggers nix build verification"
assert_contains "$(cat "$combo_repo/pkgs/_sources/generated.json")" "1.15.0-beta.9" "nvfetcher updates generated.json"
assert_contains "$(cat "$combo_repo/pkgs/mygo.nix")" "1.0.1" "nix-update updates remaining vendorHash package"
assert_contains "$combo_out" "[bump] all 2 package(s) updated" "combined batch reports total updated count"

# ---------------------------------------------------------------------------
# 3. nvfetcher build failure rolls back generated.{nix,json}
# ---------------------------------------------------------------------------

nvrb_repo="$work_dir/nv-rollback"
make_fake_repo "$nvrb_repo"

cat >"$nvrb_repo/pkgs/nvfetcher.toml" <<'EOF'
[sing-box]
src.github = "SagerNet/sing-box"
fetch.url = "https://example.test/sing-box-$ver.tar.gz"
EOF

printf '{ fetchurl }: { sing-box = { version = "1.15.0-beta.8"; }; }\n' >"$nvrb_repo/pkgs/_sources/generated.nix"
printf '{"sing-box":{"version":"1.15.0-beta.8"}}\n' >"$nvrb_repo/pkgs/_sources/generated.json"
cp "$nvrb_repo/pkgs/_sources/generated.nix" "$work_dir/nv.orig.nix"
cp "$nvrb_repo/pkgs/_sources/generated.json" "$work_dir/nv.orig.json"

cat >"$nvrb_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ] && [[ "$*" == *"bumpMatrix"* ]]; then
	printf '{"sing-box":null}\n'
	exit 0
fi
if [ "${1:-}" = "eval" ] && [[ "$*" == *"nvfetcher.toml"* ]]; then
	printf '["sing-box"]\n'
	exit 0
fi
if [ "${1:-}" = "build" ]; then
	echo "error: install check failed" >&2
	exit 1
fi
exit 0
EOF
chmod +x "$nvrb_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$nvrb_repo/bin/nix"

cat >"$nvrb_repo/bin/nvfetcher" <<'EOF'
#!/usr/bin/env bash
printf '{"sing-box":{"version":"1.15.0-beta.9"}}\n' >pkgs/_sources/generated.json
printf '{ fetchurl }: { sing-box = { version = "1.15.0-beta.9"; }; }\n' >pkgs/_sources/generated.nix
EOF
chmod +x "$nvrb_repo/bin/nvfetcher"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$nvrb_repo/bin/nvfetcher"

nvrb_out="$(PATH="$nvrb_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$nvrb_repo/scripts/bump-packages.sh" sing-box 2>&1)" && nvrb_rc=0 || nvrb_rc=$?
assert_eq "$nvrb_rc" "1" "nvfetcher build failure exits 1"
assert_contains "$nvrb_out" "[bump] sing-box failed; rolled back pkgs/_sources/generated.{nix,json}" "nvfetcher build failure logs rollback"
if cmp -s "$work_dir/nv.orig.nix" "$nvrb_repo/pkgs/_sources/generated.nix" && cmp -s "$work_dir/nv.orig.json" "$nvrb_repo/pkgs/_sources/generated.json"; then
	pass "nvfetcher build failure restored generated.{nix,json} byte-for-byte"
else
	fail "nvfetcher build failure did NOT restore generated.{nix,json}"
fi

# ---------------------------------------------------------------------------
# 4. Normal unchanged nix-update package hits git shim exit-42 noop path
# ---------------------------------------------------------------------------

noop_repo="$work_dir/noop"
make_fake_repo "$noop_repo"

cat >"$noop_repo/pkgs/kero.nix" <<'EOF'
{ version ? "2.1.36" }: { inherit version; }
EOF

cat >"$noop_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ] && [[ "$*" == *"bumpMatrix"* ]]; then
	cat <<'JSON'
{
  "kero": {
    "flags": ["--build"],
    "version": "2.1.36",
    "buildId": null,
    "file": "pkgs/kero.nix"
  }
}
JSON
	exit 0
fi
exit 0
EOF
chmod +x "$noop_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$noop_repo/bin/nix"

cat >"$noop_repo/bin/nix-update" <<'EOF'
#!/usr/bin/env bash
git diff --word-diff=porcelain pkgs/kero.nix
EOF
chmod +x "$noop_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$noop_repo/bin/nix-update"

noop_out="$(PATH="$noop_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$noop_repo/scripts/bump-packages.sh" kero 2>&1)" && noop_rc=0 || noop_rc=$?
assert_eq "$noop_rc" "0" "normal unchanged nix-update package exits 0 via git shim noop"
assert_contains "$noop_out" "[bump] kero: already current" "normal unchanged nix-update package logs already current"

# ---------------------------------------------------------------------------
# 5. Rollback on failed partial write keeps earlier & later bumps intact
# ---------------------------------------------------------------------------

rb_repo="$work_dir/rollback"
make_fake_repo "$rb_repo"

cat >"$rb_repo/pkgs/alpha.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$rb_repo/pkgs/beta.nix" <<'EOF'
{ version ? "2.0.0", hash ? "sha256-original=" }: { inherit version hash; }
EOF
cp "$rb_repo/pkgs/beta.nix" "$work_dir/beta.orig.nix"

cat >"$rb_repo/pkgs/omega.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$rb_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ] && [[ "$*" == *"bumpMatrix"* ]]; then
	cat <<'JSON'
{
  "alpha": {
    "flags": ["--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": "pkgs/alpha.nix"
  },
  "beta": {
    "flags": ["--build"],
    "version": "2.0.0",
    "buildId": null,
    "file": "pkgs/beta.nix"
  },
  "omega": {
    "flags": ["--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": "pkgs/omega.nix"
  }
}
JSON
	exit 0
fi
exit 0
EOF
chmod +x "$rb_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$rb_repo/bin/nix"

cat >"$rb_repo/bin/nix-update" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
case "$*" in
*legacyPackages.x86_64-linux.alpha*)
	perl -pi -e 's/1\.0\.0/1.1.0/g' pkgs/alpha.nix
	;;
*legacyPackages.x86_64-linux.beta*)
	perl -pi -e 's/2\.0\.0/2.1.0/g' pkgs/beta.nix
	echo "error: build failed for beta" >&2
	exit 1
	;;
*legacyPackages.x86_64-linux.omega*)
	perl -pi -e 's/1\.0\.0/1.2.0/g' pkgs/omega.nix
	;;
esac
EOF
chmod +x "$rb_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$rb_repo/bin/nix-update"

rb_out="$(PATH="$rb_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$rb_repo/scripts/bump-packages.sh" alpha beta omega 2>&1)" && rb_rc=0 || rb_rc=$?
assert_eq "$rb_rc" "1" "batch with one failing package exits 1"
assert_contains "$rb_out" "[bump] beta failed; rolled back pkgs/beta.nix" "failing package logs rollback"
if cmp -s "$work_dir/beta.orig.nix" "$rb_repo/pkgs/beta.nix"; then
	pass "failed package restored byte-for-byte to pre-bump contents"
else
	fail "failed package was NOT restored to pre-bump contents"
fi
assert_contains "$(cat "$rb_repo/pkgs/alpha.nix")" '1.1.0' "earlier successful package stays updated"
assert_contains "$(cat "$rb_repo/pkgs/omega.nix")" '1.2.0' "later package in batch still succeeds"

# ---------------------------------------------------------------------------
# 6. Rollback on TERM signal mid-bump (nix-update)
# ---------------------------------------------------------------------------

sig_repo="$work_dir/signal"
make_fake_repo "$sig_repo"

cat >"$sig_repo/pkgs/alpha.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$sig_repo/pkgs/beta.nix" <<'EOF'
{ version ? "1.0.0", hash ? "sha256-orig=" }: { inherit version hash; }
EOF
cp "$sig_repo/pkgs/beta.nix" "$work_dir/sig-beta.orig.nix"

cat >"$sig_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ] && [[ "$*" == *"bumpMatrix"* ]]; then
	cat <<'JSON'
{
  "alpha": {
    "flags": ["--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": "pkgs/alpha.nix"
  },
  "beta": {
    "flags": ["--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": "pkgs/beta.nix"
  }
}
JSON
	exit 0
fi
exit 0
EOF
chmod +x "$sig_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$sig_repo/bin/nix"

sig_pid_file="$sig_repo/bump.pid"
cat >"$sig_repo/bin/nix-update" <<EOF
#!/usr/bin/env bash
set -euo pipefail
case "\$*" in
*legacyPackages.x86_64-linux.alpha*)
	perl -pi -e 's/1\.0\.0/1.1.0/g' pkgs/alpha.nix
	;;
*legacyPackages.x86_64-linux.beta*)
	perl -pi -e 's/1\.0\.0/1.9.9/g' pkgs/beta.nix
	kill -TERM "\$(cat "$sig_pid_file")"
	exit 143
	;;
esac
EOF
chmod +x "$sig_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$sig_repo/bin/nix-update"

sig_log="$sig_repo/out.log"
(
	echo "$BASHPID" >"$sig_pid_file"
	exec env PATH="$sig_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$sig_repo/scripts/bump-packages.sh" alpha beta
) >"$sig_log" 2>&1 && sig_rc=0 || sig_rc=$?
if [ "$sig_rc" -ne 0 ]; then
	pass "TERM signal terminates bump-packages.sh with non-zero status ($sig_rc)"
else
	fail "TERM signal unexpectedly exited 0"
fi
sig_out="$(cat "$sig_log")"
assert_contains "$sig_out" "[bump] beta interrupted (TERM); rolled back pkgs/beta.nix" "TERM signal logs rollback"
if cmp -s "$work_dir/sig-beta.orig.nix" "$sig_repo/pkgs/beta.nix"; then
	pass "TERM signal restored in-flight package byte-for-byte"
else
	fail "TERM signal did NOT restore in-flight package"
fi
assert_contains "$(cat "$sig_repo/pkgs/alpha.nix")" '1.1.0' "TERM signal preserves earlier successful package"

# ---------------------------------------------------------------------------
# 7. Fallback checksum warning when bumpMatrix has file: null
# ---------------------------------------------------------------------------

fb_repo="$work_dir/fallback"
make_fake_repo "$fb_repo"

cat >"$fb_repo/pkgs/orphan.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$fb_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ] && [[ "$*" == *"bumpMatrix"* ]]; then
	cat <<'JSON'
{
  "orphan": {
    "flags": ["--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": null
  }
}
JSON
	exit 0
fi
exit 0
EOF
chmod +x "$fb_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$fb_repo/bin/nix"

cat >"$fb_repo/bin/nix-update" <<'EOF'
#!/usr/bin/env bash
perl -pi -e 's/1\.0\.0/1.0.1/g' pkgs/orphan.nix
exit 1
EOF
chmod +x "$fb_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$fb_repo/bin/nix-update"

fb_out="$(PATH="$fb_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$fb_repo/scripts/bump-packages.sh" orphan 2>&1)" && fb_rc=0 || fb_rc=$?
assert_eq "$fb_rc" "1" "fallback unresolved package exits 1"
assert_contains "$fb_out" "check 'jj diff' and restore only that file before retrying" "fallback prints checksum dirty warning when file is unresolved"

if ((failures > 0)); then
	printf '%d test(s) failed\n' "$failures" >&2
	exit 1
fi
printf 'All scripts-tests passed.\n'

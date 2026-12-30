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

unit_bin="$work_dir/unit-bin"
mkdir -p "$unit_bin"

cat >"$unit_bin/curl" <<'EOF'
#!/usr/bin/env bash
url="${*: -1}"
case "$url" in
*valid-app.yml)
	cat <<'YML'
version: 2.43.1
files:
  - url: https://storage.googleapis.com/antigravity-public/antigravity-hub/2.43.1-4643048328658944/linux-x64/Antigravity.tar.gz
YML
	;;
*mismatch-app.yml)
	cat <<'YML'
version: 2.44.0
files:
  - url: https://storage.googleapis.com/antigravity-public/antigravity-hub/2.43.1-4643048328658944/linux-x64/Antigravity.tar.gz
YML
	;;
*missing-ver-app.yml)
	printf 'files:\n  - url: https://example.com/2.43.1-123/app.tar.gz\n'
	;;
*valid-manifest.json)
	printf '{"version":"1.2.3"}\n'
	;;
*bad-manifest.json)
	printf '{"version":"not a version!"}\n'
	;;
*empty-manifest.json)
	printf '{}\n'
	;;
*maven-metadata.xml)
	cat <<'XML'
<metadata>
  <versioning>
    <latest>9.6.0-alpha12</latest>
    <release>9.6.0-alpha12</release>
    <versions>
      <version>9.5.9</version>
      <version>9.5.29</version>
      <version>9.6.0-alpha12</version>
      <version>9.6.0-beta1</version>
    </versions>
  </versioning>
</metadata>
XML
	;;
*maven-prerelease-only.xml)
	printf '<metadata><versioning><versions><version>1.0.0-alpha1</version></versions></versioning></metadata>\n'
	;;
*)
	echo "unexpected url: $url" >&2
	exit 22
	;;
esac
EOF
chmod +x "$unit_bin/curl"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$unit_bin/curl"

# Source bump-packages.sh in a subshell with no nix/nix-update on PATH to confirm
# sourcing does not execute main() or setup_shims().
run_unit_tests() {
	# shellcheck source=/dev/null
	source "$repo_src/scripts/bump-packages.sh"

	# version_newer tests
	version_newer "2.0.0" "1.9.9" || exit 10
	version_newer "1.10.0" "1.9.0" || exit 11
	version_newer "v2.1.0" "2.0.9" || exit 12
	! version_newer "2.1.0" "2.1" || exit 13
	version_newer "2.1.1" "2.1" || exit 14
	! version_newer "2.1.0" "2.1.0" || exit 15
	! version_newer "1.9.0" "2.0.0" || exit 16
	version_newer "2.0.0-rc1" "1.9.9" || exit 17
	! version_newer "2.0.0-rc2" "2.0.0-rc1" || exit 18
	version_newer "1.09" "1.08" || exit 19

	# app_manifest_release tests
	out="$(app_manifest_release "https://example.test/valid-app.yml")"
	[ "$(sed -n 1p <<<"$out")" = "2.43.1" ] || exit 20
	[ "$(sed -n 2p <<<"$out")" = "4643048328658944" ] || exit 21
	! app_manifest_release "https://example.test/mismatch-app.yml" || exit 22
	! app_manifest_release "https://example.test/missing-ver-app.yml" || exit 23

	# NET_RETRY_RE retry behavior via run_nix_update
	# shellcheck disable=SC2034 # read by sourced run_nix_update
	retries=2
	# shellcheck disable=SC2034 # read by sourced run_nix_update
	retry_delay=0
	count_file="$work_dir/retry-count"

	# Transient network errors retry and succeed on attempt 3
	printf '0\n' >"$count_file"
	# shellcheck disable=SC2317,SC2329 # invoked indirectly by run_nix_update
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
	run_nix_update "flaky-pkg" flaky_net >/dev/null 2>&1 || exit 50
	[ "$(cat "$count_file")" = "3" ] || exit 51

	# Deterministic error does NOT retry
	printf '0\n' >"$count_file"
	# shellcheck disable=SC2317,SC2329 # invoked indirectly by run_nix_update
	deterministic_err() {
		local n
		n="$(cat "$count_file")"
		n=$((n + 1))
		printf '%s\n' "$n" >"$count_file"
		echo "VersionError: Please specify the version" >&2
		return 1
	}
	! run_nix_update "det-pkg" deterministic_err >/dev/null 2>&1 || exit 52
	[ "$(cat "$count_file")" = "1" ] || exit 53

	# Persistent transient error stops after retries + 1 attempts
	printf '0\n' >"$count_file"
	# shellcheck disable=SC2317,SC2329 # invoked indirectly by run_nix_update
	always_503() {
		local n
		n="$(cat "$count_file")"
		n=$((n + 1))
		printf '%s\n' "$n" >"$count_file"
		echo "HTTP 503 Service Unavailable" >&2
		return 1
	}
	! run_nix_update "down-pkg" always_503 >/dev/null 2>&1 || exit 54
	[ "$(cat "$count_file")" = "3" ] || exit 55
}

if (PATH="$unit_bin:$PATH" run_unit_tests); then
	pass "unit tests (BASH_SOURCE guard, version_newer, app_manifest_release, NET_RETRY_RE)"
else
	fail "unit tests failed (exit $?)"
fi

# ---------------------------------------------------------------------------
# Helper to scaffold an isolated fake repo for end-to-end tests
# ---------------------------------------------------------------------------

make_fake_repo() {
	local dir="$1"
	mkdir -p "$dir/scripts" "$dir/pkgs" "$dir/bin"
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
# 2. Same-version buildId hotfix (jj-only checkout, bypasses git shim exit-42)
# ---------------------------------------------------------------------------

hotfix_repo="$work_dir/hotfix"
make_fake_repo "$hotfix_repo"

cat >"$hotfix_repo/pkgs/antigravity-hub.nix" <<'EOF'
{
  version ? "2.43.1",
  buildId ? "1111111111",
  hash ? "sha256-oldhash=",
}:
{ inherit version buildId hash; }
EOF

cat >"$hotfix_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ]; then
	cat <<'JSON'
{
  "antigravity-hub": {
    "flags": ["--build", "--bump-app-manifest=https://example.test/app.yml"],
    "version": "2.43.1",
    "buildId": "1111111111",
    "file": "pkgs/antigravity-hub.nix"
  }
}
JSON
	exit 0
fi
exit 0
EOF
chmod +x "$hotfix_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$hotfix_repo/bin/nix"

cat >"$hotfix_repo/bin/curl" <<'EOF'
#!/usr/bin/env bash
cat <<'YML'
version: 2.43.1
files:
  - url: https://storage.googleapis.com/antigravity-public/antigravity-hub/2.43.1-2222222222/linux-x64/Antigravity.tar.gz
YML
EOF
chmod +x "$hotfix_repo/bin/curl"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$hotfix_repo/bin/curl"

hotfix_args_log="$hotfix_repo/nix-update-args.log"
cat >"$hotfix_repo/bin/nix-update" <<EOF
#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "\$*" >"$hotfix_args_log"
# Probe git diff --word-diff=porcelain exactly as real nix-update does when version == current.
git diff --word-diff=porcelain pkgs/antigravity-hub.nix
# Confirm buildId was already updated before nix-update ran.
grep -q '2222222222' pkgs/antigravity-hub.nix
# Simulate hash refresh.
perl -pi -e 's/sha256-oldhash=/sha256-newhash=/g' pkgs/antigravity-hub.nix
EOF
chmod +x "$hotfix_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$hotfix_repo/bin/nix-update"

hotfix_out="$(PATH="$hotfix_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$hotfix_repo/scripts/bump-packages.sh" antigravity-hub 2>&1)" && hotfix_rc=0 || hotfix_rc=$?
assert_eq "$hotfix_rc" "0" "same-version buildId hotfix exits 0"
assert_contains "$hotfix_out" "same-version hotfix 2.43.1 (1111111111 -> 2222222222)" "same-version hotfix logs transition"
assert_contains "$(cat "$hotfix_args_log")" "--build" "same-version hotfix passes --build to nix-update"
assert_contains "$(cat "$hotfix_args_log")" "--version=2.43.1" "same-version hotfix passes --version to nix-update"
assert_contains "$(cat "$hotfix_repo/pkgs/antigravity-hub.nix")" 'buildId ? "2222222222"' "same-version hotfix updates buildId"
assert_contains "$(cat "$hotfix_repo/pkgs/antigravity-hub.nix")" 'hash ? "sha256-newhash="' "same-version hotfix refreshes asset hash"

# ---------------------------------------------------------------------------
# 3. Same-version same-buildId skips cleanly without invoking nix-update
# ---------------------------------------------------------------------------

skip_repo="$work_dir/skip"
make_fake_repo "$skip_repo"

cat >"$skip_repo/pkgs/antigravity-hub.nix" <<'EOF'
{
  version ? "2.43.1",
  buildId ? "1111111111",
  hash ? "sha256-oldhash=",
}:
{ inherit version buildId hash; }
EOF

cat >"$skip_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ]; then
	cat <<'JSON'
{
  "antigravity-hub": {
    "flags": ["--build", "--bump-app-manifest=https://example.test/app.yml"],
    "version": "2.43.1",
    "buildId": "1111111111",
    "file": "pkgs/antigravity-hub.nix"
  }
}
JSON
	exit 0
fi
exit 0
EOF
chmod +x "$skip_repo/bin/nix"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$skip_repo/bin/nix"

cat >"$skip_repo/bin/curl" <<'EOF'
#!/usr/bin/env bash
cat <<'YML'
version: 2.43.1
files:
  - url: https://storage.googleapis.com/antigravity-public/antigravity-hub/2.43.1-1111111111/linux-x64/Antigravity.tar.gz
YML
EOF
chmod +x "$skip_repo/bin/curl"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$skip_repo/bin/curl"

skip_called="$skip_repo/nix-update-called"
cat >"$skip_repo/bin/nix-update" <<EOF
#!/usr/bin/env bash
touch "$skip_called"
exit 99
EOF
chmod +x "$skip_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$skip_repo/bin/nix-update"

skip_out="$(PATH="$skip_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$skip_repo/scripts/bump-packages.sh" antigravity-hub 2>&1)" && skip_rc=0 || skip_rc=$?
assert_eq "$skip_rc" "0" "same-version same-buildId exits 0"
if [ ! -e "$skip_called" ]; then
	pass "same-version same-buildId skips nix-update"
else
	fail "same-version same-buildId unexpectedly invoked nix-update"
fi
assert_contains "$skip_out" "not older than 2.43.1 (1111111111)" "same-version same-buildId logs skip reason"

# ---------------------------------------------------------------------------
# 4. Normal unchanged package still hits git shim exit-42 noop path
# ---------------------------------------------------------------------------

noop_repo="$work_dir/noop"
make_fake_repo "$noop_repo"

cat >"$noop_repo/pkgs/sing-box.nix" <<'EOF'
{ version ? "1.12.0" }: { inherit version; }
EOF

cat >"$noop_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ]; then
	cat <<'JSON'
{
  "sing-box": {
    "flags": ["--build"],
    "version": "1.12.0",
    "buildId": null,
    "file": "pkgs/sing-box.nix"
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
git diff --word-diff=porcelain pkgs/sing-box.nix
EOF
chmod +x "$noop_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$noop_repo/bin/nix-update"

noop_out="$(PATH="$noop_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$noop_repo/scripts/bump-packages.sh" sing-box 2>&1)" && noop_rc=0 || noop_rc=$?
assert_eq "$noop_rc" "0" "normal unchanged package exits 0 via git shim noop"
assert_contains "$noop_out" "[bump] sing-box: already current" "normal unchanged package logs already current"

# ---------------------------------------------------------------------------
# 5. Rollback on failed partial write keeps earlier & later bumps intact
# ---------------------------------------------------------------------------

rb_repo="$work_dir/rollback"
make_fake_repo "$rb_repo"

cat >"$rb_repo/pkgs/alpha.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$rb_repo/pkgs/antigravity-hub.nix" <<'EOF'
{
  version ? "2.43.1",
  buildId ? "1111111111",
  hash ? "sha256-original=",
}:
{ inherit version buildId hash; }
EOF
cp "$rb_repo/pkgs/antigravity-hub.nix" "$work_dir/antigravity-hub.orig.nix"

cat >"$rb_repo/pkgs/omega.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$rb_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ]; then
	cat <<'JSON'
{
  "alpha": {
    "flags": ["--build"],
    "version": "1.0.0",
    "buildId": null,
    "file": "pkgs/alpha.nix"
  },
  "antigravity-hub": {
    "flags": ["--build", "--bump-app-manifest=https://example.test/app.yml"],
    "version": "2.43.1",
    "buildId": "1111111111",
    "file": "pkgs/antigravity-hub.nix"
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

cat >"$rb_repo/bin/curl" <<'EOF'
#!/usr/bin/env bash
cat <<'YML'
version: 2.44.0
files:
  - url: https://storage.googleapis.com/antigravity-public/antigravity-hub/2.44.0-3333333333/linux-x64/Antigravity.tar.gz
YML
EOF
chmod +x "$rb_repo/bin/curl"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$rb_repo/bin/curl"

cat >"$rb_repo/bin/nix-update" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
case "$*" in
*legacyPackages.x86_64-linux.alpha*)
	perl -pi -e 's/1\.0\.0/1.1.0/g' pkgs/alpha.nix
	;;
*legacyPackages.x86_64-linux.antigravity-hub*)
	# Mutate version in addition to write_build_id's mutation, then fail.
	perl -pi -e 's/2\.43\.1/2.44.0/g' pkgs/antigravity-hub.nix
	echo "error: build failed for antigravity-hub" >&2
	exit 1
	;;
*legacyPackages.x86_64-linux.omega*)
	perl -pi -e 's/1\.0\.0/1.2.0/g' pkgs/omega.nix
	;;
esac
EOF
chmod +x "$rb_repo/bin/nix-update"
sed -i "1s|^#!/usr/bin/env bash$|#!$BASH|" "$rb_repo/bin/nix-update"

rb_out="$(PATH="$rb_repo/bin:$PATH" BUMP_RETRY_DELAY=0 bash "$rb_repo/scripts/bump-packages.sh" alpha antigravity-hub omega 2>&1)" && rb_rc=0 || rb_rc=$?
assert_eq "$rb_rc" "1" "batch with one failing package exits 1"
assert_contains "$rb_out" "[bump] antigravity-hub failed; rolled back pkgs/antigravity-hub.nix" "failing package logs rollback"
if cmp -s "$work_dir/antigravity-hub.orig.nix" "$rb_repo/pkgs/antigravity-hub.nix"; then
	pass "failed package restored byte-for-byte to pre-bump contents"
else
	fail "failed package was NOT restored to pre-bump contents"
fi
assert_contains "$(cat "$rb_repo/pkgs/alpha.nix")" '1.1.0' "earlier successful package stays updated"
assert_contains "$(cat "$rb_repo/pkgs/omega.nix")" '1.2.0' "later package in batch still succeeds"

# ---------------------------------------------------------------------------
# 6. Rollback on TERM signal mid-bump
# ---------------------------------------------------------------------------

sig_repo="$work_dir/signal"
make_fake_repo "$sig_repo"

cat >"$sig_repo/pkgs/alpha.nix" <<'EOF'
{ version ? "1.0.0" }: { inherit version; }
EOF

cat >"$sig_repo/pkgs/beta.nix" <<'EOF'
{ version ? "1.0.0", hash ? "sha256-orig=" }: { inherit version hash; }
EOF
cp "$sig_repo/pkgs/beta.nix" "$work_dir/beta.orig.nix"

cat >"$sig_repo/bin/nix" <<'EOF'
#!/usr/bin/env bash
if [ "${1:-}" = "eval" ]; then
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
if cmp -s "$work_dir/beta.orig.nix" "$sig_repo/pkgs/beta.nix"; then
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
if [ "${1:-}" = "eval" ]; then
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

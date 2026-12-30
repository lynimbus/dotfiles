#!/usr/bin/env bash
set -euo pipefail
# shellcheck source=scripts/lib.sh
source "$(dirname "$0")/lib.sh"
cd "$repo_dir" || exit 1

tmp="$(mktemp)"
trap 'rm -f "$tmp"' EXIT
OVERVIEW_INCLUDE_ICONS=false nix eval --json -f pkgs/overview/data.nix | jq . > "$tmp"
mv -f "$tmp" pkgs/overview/snapshot.json

default:
    @just --list

switch:
    nh os switch .

# Make the new generation the boot default without activating it.
stage:
    nh os boot .

# Activate now without making it the boot default, so a reboot reverts.
try:
    nh os test .

build:
    nh os build .

update:
    scripts/update-flake.sh
    scripts/snapshot-overview.sh

# Update flake inputs, bump rolling packages, refresh the overview snapshot,
# and run all flake checks in sequence.
update-all:
    scripts/update-flake.sh
    scripts/bump-packages.sh
    scripts/snapshot-overview.sh
    nix flake check

# Move rolling packages in pkgs/ to their latest upstream releases:
# nvfetcher-managed entries from pkgs/nvfetcher.toml first, then remaining
# nix-update packages declared with passthru.bump (e.g. Go vendorHash builds).
#   just bump                 # every rolling package
#   just bump sing-box mygo   # just those
bump *pkgs:
    scripts/bump-packages.sh {{pkgs}}
    scripts/snapshot-overview.sh

# Format all Nix files with nixfmt-tree.
fmt:
    nix fmt

# Run fast local pre-commit checks (nixfmt, deadnix, shellcheck, gofmt, clang-format, yamllint).
pre-commit:
    .githooks/pre-commit

# Run local shell test suites without building the full flake.
test:
    bash checks/scripts-tests.sh
    scripts/test-umbriel-gtk-input-hooks.sh

# Run all flake checks.
check:
    nix flake check

# Run unified self-verification: formatter check and all flake checks
# (includes repo-hygiene, pkg-invariants, nixos-eval, and overview-snapshot).
verify:
    nix fmt -- --ci
    just check

# Refresh the embedded fallback snapshot shipped inside the overview desktop app.
# Evaluates purely (includeIcons = false) without building packages, and writes
# to a temp file first so snapshot.json is replaced atomically.
snapshot:
    scripts/snapshot-overview.sh

# Generate a package with nix-init and land it in pkgs/ in this repo's shape;
# overlay.nix picks the file up automatically. version may be omitted.
#   just scaffold https://github.com/owner/repo 1.2.3
scaffold url version="":
    scripts/scaffold-package.sh "{{url}}" "{{version}}"

# List the generations that `undo` can return to.
gens:
    nixos-rebuild list-generations

# Return to the previous generation and make it the boot default.
undo:
    nh os rollback

gc:
    sudo nix-collect-garbage -d --delete-older-than 3d
    nix store optimise

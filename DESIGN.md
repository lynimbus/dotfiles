# Design

## Architecture Layering

- `flake.nix` — Single shared `pkgs` instance (with overlays) plus `pkgsStable` (`nixos-26.11`) and unified `moduleArgs`, reused across `nixosConfigurations.nixos`, `packages`, `legacyPackages`, `checks`, and `formatter`.
- `overlay.nix` — Auto-discovers `pkgs/*.nix` (one file per local package). Each package declares `passthru.bump` (`list` or `null`) so `just bump` stays data-driven without editing scripts.
- `lib/` — Shared derivation builders (e.g. `lib/build-mygo-app.nix`).
- `modules/{core,desktop,shell,dev,ai,network,gaming,media}/` — Scenario modules wired from `modules/default.nix`. Frequently tuned configs use `liveFiles` (`mkOutOfStoreSymlink`) to edit without full rebuilds.
- `pkgs/overview/` — Go desktop overview app reading `mk-data.nix` and `snapshot.json` (refresh with `just snapshot` when scenario metadata changes).
- `checks/` & `.githooks/pre-commit` — Executable repository invariants. Recurring rules belong here rather than in prose.
- `scripts/` — Thin Bash automation helpers linted by `shellcheck` and tested by `checks/scripts-tests.sh`.

## Language & Scripting Policy

- Prefer pure Nix (using `builtins.fromJSON` / `builtins.fromTOML`), Go, TypeScript/JS, or thin Bash scripts for repo automation.
- **No custom Python scripts** in this repo; keep `python3` in toolchains only where upstream or external tools require it.
- Use `pkgs.writeShellApplication` instead of `writeShellScript`/`writeShellScriptBin` in `modules/**/*.nix` (enforced by `checks/repo-hygiene.nix`).
- Avoid inline `#!...bash` recipes in `justfile`; extract shell logic into `scripts/` so `shellcheck` covers it (enforced by `checks/repo-hygiene.nix`).

## Minimalism & `lib.mkForce`

- Do not duplicate upstream defaults, wrappers, or workarounds.
- Avoid unnecessary `lib.mkForce`; override narrowly only when upstream leaves no cleaner option. Current intentional uses:
  - `modules/core/nix.nix` — explicit `substituters` mirror/cache priority order.
  - `modules/desktop/apps.nix` — disable `todeskd` autostart (`wantedBy = lib.mkForce [ ]`).
  - `modules/desktop/luciole.nix` — override only `FileChooser` inside Umbriel's portal config.

## Small-Step, Conservative, Rollbackable Changes

- Keep commits atomic and linear via `jj` with Conventional Commits (`<type>(<scope>): <summary>`).
- Never delete or rewrite an entire running desktop module in one step; change incrementally so breakage is isolated and reversible.
- Prefer `just try` (`nh os test`) or `just stage` (`nh os boot`) before `just switch`. Keep generations inspectable (`just gens`) and rollback one command away (`just undo`).
- Agents must run `just verify` after edits and must not run `just switch`, push, or restart Alma unless explicitly asked.

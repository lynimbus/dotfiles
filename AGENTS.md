# Agent Instructions

- Use `jj` (not bare `git`). Commit directly with Conventional Commits (`jj commit -m "<type>(<scope>): <summary>"`); never push unless asked.
- Keep commits and PRs atomic: ablate redundant edits, split distinct concerns into atomic commits, and verify each independently (`just check`).
- Keep NixOS, Home Manager, and package configs minimal: do not duplicate upstream defaults, wrappers, or workarounds.
- Encode recurring rules in `flake.nix` `checks` rather than prose.

# Agent Instructions

- Use `jj` (not bare `git`). Run `just check` before finishing, then commit directly with `jj commit -m "<type>(<scope>): <summary>"` (Conventional Commits). Never push unless asked.
- Keep NixOS, Home Manager, and package configs minimal: do not duplicate upstream defaults, wrappers, or workarounds.
- Encode recurring rules in `flake.nix` `checks` rather than prose.
- NixOS host: run missing CLI tools via `nix shell nixpkgs#<pkg> -c ...` or `, <cmd>`.

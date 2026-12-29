# Agent Instructions

See `PRODUCT.md`, `DESIGN.md`, `SECURITY.md`.

- Use `jj` (not bare `git`), Conventional Commits (`<type>(<scope>): <summary>`); never push unless asked.
- Keep edits atomic and minimal: do not duplicate upstream defaults, wrappers, or workarounds.
- After edits, run `just verify` (covers `nix fmt -- --ci`, `just check`, and `repo-hygiene`). Do not run `just switch` or restart Alma.
- Encode recurring rules in `flake.nix` `checks` rather than prose.

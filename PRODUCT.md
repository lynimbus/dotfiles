# Product

Single-host declarative NixOS + Home Manager flake for `lynimbus`'s laptop workstation (`nixos`, `x86_64-linux`).

## Stack

- **OS & Kernel**: NixOS (`nixos-unstable` with `nixos-26.11` fallback via `pkgsStable`) and `nix-cachyos-kernel`.
- **Desktop**: Umbriel Wayland compositor, Noctalia shell, Luciole file manager, fcitx5-rime.
- **Networking**: `sing-box` proxy, NetworkManager, client-only SSH.
- **User Environment**: Home Manager, Fish, Ghostty, Helix, Jujutsu/Git, AI & dev toolchains, local Go overview app (`pkgs/overview`).

## Non-Goals

- Not a multi-host fleet template or general-purpose NixOS distribution.
- Runtime secrets and private keys are never managed in this repo.

## Docs

- `AGENTS.md` — agent workflow, commit rules, and verification mandate.
- `DESIGN.md` — architecture layering, language policy, `mkForce` rules, and rollback discipline.
- `SECURITY.md` — SSH posture, secrets handling, proxy/firewall boundaries, and CI supply chain.
- `justfile` — daily commands (`just verify`, `just check`, `just try`, `just undo`).

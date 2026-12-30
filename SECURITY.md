# Security

## Host Access & SSH

- **No inbound `sshd`**: `services.openssh` is not enabled and no `authorizedKeys` are configured. This host is SSH client-only.
- **Post-quantum KEX**: `programs.ssh` sets `enableDefaultConfig = false` and enforces `mlkem768x25519-sha256` and `sntrup761x25519-sha512` globally (`modules/network/ssh.nix`), with `services.ssh-agent` enabled.
- Only the public key (`sshPublicKey`) appears in `flake.nix` (used for commit signing verification / `allowedSigners`). Private keys (`~/.ssh/id_ed25519`, etc.) stay outside the repo and `/nix/store`.

## Secrets & Local State

- **No secrets in git or `/nix/store`**: credentials, tokens, and proxy node configs must never be committed or embedded in derivations.
- `/etc/sing-box/*.json` stays outside Nix via the mutable `system.etc.overlay` (`modules/core/base.nix`, `modules/network/sing-box.nix`).
- The login password hash lives at `/var/lib/nixos/user-password-hash`; `modules/core/password-guard.nix` guards against silent account lockout if `/etc` overlay starts clean.
- GitHub API tokens for Nix/update scripts are read from the environment (`gh auth token` or `GITHUB_TOKEN` in `scripts/lib.sh`), never hardcoded.
- `.gitignore` excludes local state/credential artifacts (`*.db`, `.beads-credential-key`, `.alma-snapshots`).
- **Workstation trade-off**: `security.sudo.wheelNeedsPassword = false` (`modules/core/users.nix`) is a deliberate single-user laptop choice; keep physical access assumptions strict and never expose inbound remote shells.

## Proxy & Firewall Boundaries

- NixOS's default firewall remains enabled with no broad wildcard TCP/UDP port openings.
- The local `sing-box` proxy for Blackhole/Docker listens on `docker0` (`172.17.0.1:7890`). `networking.firewall.interfaces."docker0".allowedTCPPorts = [ 7890 ]` scopes access strictly to `docker0`, keeping port `7890` closed on Wi-Fi/LAN (`modules/ai/blackhole.nix`).
- `iptables -t mangle PREROUTING` marks `172.17.0.0/16` strictly on `-i docker0` with `0x2024/0x2027` (`modules/ai/blackhole.nix`) so Docker traffic bypasses `sing-box` TUN interception cleanly without letting other interfaces spoof the bypass mark.
- `radminvpn0` is left unmanaged by NetworkManager and kept out of `networking.firewall.trustedInterfaces` (`modules/network/radmin-vpn.nix`, enforced by `checks/module-wiring.nix`); inbound peer ports must be explicitly allowlisted under `networking.firewall.interfaces."radminvpn0"`.

## Verification & CI Supply Chain

- `.github/workflows/ci.yml` runs with read-only `permissions: contents: read` and commit-SHA-pinned GitHub Actions.
- Run `just verify` locally before committing to execute formatting, lint, NixOS evaluation, package invariants, and `repo-hygiene` checks.

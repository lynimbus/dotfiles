{
  lib,
  pkgs,
  username,
  homeDirectory,
  ...
}:

let
  sccacheDir = "${homeDirectory}/.cache/sccache";
  sccacheSize = "20G";
in
{
  # Remove the legacy shared /var/cache/sccache directory (and its nixbld ACLs)
  # so Nix build sandboxes cannot read or poison host compiler cache entries.
  systemd.tmpfiles.rules = [
    "R /var/cache/sccache - - - -"
  ];

  home-manager.users.${username} = {
    # Keep the user's sccache directory private (0700).
    systemd.user.tmpfiles.rules = [
      "d ${sccacheDir} 0700 - - -"
    ];

    # Rust toolchain. rustup also ships bin/cargo, bin/rustc, and zsh _cargo
    # completion, which collide with nixpkgs's toolchain in buildEnv (rustc
    # already has priority 10, so lowPrio's 10 still collides). Priority 20
    # keeps nixpkgs cargo/rustc working until a rustup toolchain is configured
    # while putting `rustup` on PATH.
    home.packages = with pkgs; [
      rustc
      cargo
      clippy
      rustfmt
      rust-analyzer
      (lib.setPrio 20 rustup)
      sccache
      mold
    ];

    home.sessionVariables = {
      SCCACHE_DIR = sccacheDir;
      SCCACHE_CACHE_SIZE = sccacheSize;
    };

    # Global Cargo defaults: cache every crate with sccache across projects and
    # link native Linux binaries with mold. Kept scoped to x86_64-unknown-linux-gnu
    # so Android/wasm cross-compilation via rustup keeps its own target linker.
    home.file.".cargo/config.toml".text = ''
      [build]
      rustc-wrapper = "${lib.getExe pkgs.sccache}"

      [target.x86_64-unknown-linux-gnu]
      linker = "${lib.getExe' pkgs.clang "clang"}"
      rustflags = ["-C", "link-arg=-fuse-ld=${lib.getExe' pkgs.mold "ld.mold"}"]
    '';
  };
}

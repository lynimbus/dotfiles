{
  lib,
  pkgs,
  username,
  ...
}:

let
  sccacheDir = "/var/cache/sccache";
  sccacheSize = "20G";

  # Share sccache with Nix sandbox builds once systemd-tmpfiles has created it,
  # falling back to ~/.cache/sccache beforehand so cargo never fails before the
  # first switch.
  sccacheWrapper = pkgs.writeShellScript "cargo-sccache-wrapper" ''
    if [ -d ${sccacheDir} ] && [ -w ${sccacheDir} ]; then
      export SCCACHE_DIR="${sccacheDir}"
    fi
    exec ${lib.getExe pkgs.sccache} "$@"
  '';
in
{
  # Expose the host's sccache directory to sandboxed builds (the trailing `?`
  # keeps builds working even before systemd-tmpfiles creates it).
  nix.settings.extra-sandbox-paths = [
    "${sccacheDir}?"
  ];

  # Share sccache between Nix's nixbld workers and the host user via setgid +
  # default POSIX ACLs so files created by any UID stay writable by all.
  systemd.tmpfiles.rules = [
    "d ${sccacheDir} 2770 root nixbld -"
    "a+ ${sccacheDir} - - - - u:${username}:rwx,g:nixbld:rwx,m::rwx,d:u:${username}:rwx,d:g:nixbld:rwx,d:m::rwx"
  ];

  home-manager.users.${username} = {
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
      rustc-wrapper = "${sccacheWrapper}"

      [target.x86_64-unknown-linux-gnu]
      linker = "${lib.getExe' pkgs.clang "clang"}"
      rustflags = ["-C", "link-arg=-fuse-ld=${lib.getExe' pkgs.mold "ld.mold"}"]
    '';
  };
}

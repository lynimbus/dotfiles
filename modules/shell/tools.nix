{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      # Everyday command line.
      ripgrep
      fd
      eza
      bat
      jq
      just
      fastfetch
      file
      libxml2
      shellcheck
      btop
      dust
      duf
      procs
      tealdeer
      hyperfine
      xh

      # Archives.
      zip
      unzip
      _7zz
      ouch
      zstd
      xz
    ];
  };
}

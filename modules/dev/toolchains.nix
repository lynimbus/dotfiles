{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      gnumake
      gcc
      pkg-config
      go
      mygo
      python3
      nodejs
      pnpm
      android-tools
      binutils
      llvm
    ];
  };
}

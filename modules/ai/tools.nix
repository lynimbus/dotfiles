{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      antigravity-cli
      antigravity-hub
      kero
    ];
  };
}

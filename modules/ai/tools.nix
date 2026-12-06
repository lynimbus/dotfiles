{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      antigravity-cli
      antigravity-hub
      herdr-core
      kero
      cindy
      paseo
      obelisk-cli
    ];
  };
}

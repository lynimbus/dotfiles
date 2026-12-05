{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      antigravity-cli
      antigravity-hub
      amp-cli
      amp-desktop
      herdr-core
      alma
      kero
      cindy
      paseo
      beads
      dolt
      obelisk-cli
      agent-purge
    ];
  };
}

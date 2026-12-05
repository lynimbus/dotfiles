{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      heroic
      protonplus
      mangohud
      umu-launcher
      wineWow64Packages.stagingFull
      winetricks
      vulkan-tools
      mesa-demos
    ];
  };
}

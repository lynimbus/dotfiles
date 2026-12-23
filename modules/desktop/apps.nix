{
  inputs,
  lib,
  pkgs,
  username,
  ...
}:

{
  imports = [
    inputs.linuxqq-wayland-fix.nixosModules.default
  ];

  # Installs qq itself (programs.linuxqq-wayland-fix.qq defaults to pkgs.qq).
  programs.linuxqq-wayland-fix.enable = true;

  # Installs pkgs.todesk (unfree, allowed globally in flake.nix) and registers
  # todeskd.service; clear wantedBy so the daemon stays stopped at boot and runs
  # only on demand (`sudo systemctl start todeskd`).
  services.todesk.enable = true;
  systemd.services.todeskd.wantedBy = lib.mkForce [ ];

  home-manager.users.${username} = {
    programs.zathura = {
      enable = true;
      options = {
        selection-clipboard = "clipboard";
        recolor = true;
        recolor-keephue = true;
        window-title-basename = true;
        statusbar-home-tilde = true;
        scroll-step = 80;
      };
    };

    home.packages = with pkgs; [
      ddcutil
      wl-clipboard
      adw-gtk3
      imv
      librewolf
      ungoogled-chromium
      browseros-neo
      ayugram-desktop
      wechat-uos
      file-roller
      qbittorrent-enhanced
      rustdesk-flutter
      overview
      oopz
    ];
  };
}

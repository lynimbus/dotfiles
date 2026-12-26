{
  inputs,
  lib,
  pkgs,
  pkgsStable,
  username,
  ...
}:

{
  imports = [
    inputs.linuxqq-wayland-fix.nixosModules.default
  ];

  # nixos-unstable bumped nettle's soname past what QQ's prebuilt
  # avsdk/librtmp.so links against (libhogweed.so.6 / libnettle.so.8).
  programs.linuxqq-wayland-fix = {
    enable = true;
    qq = pkgs.qq.overrideAttrs (old: {
      buildInputs = (old.buildInputs or [ ]) ++ [ pkgsStable.nettle ];
    });
  };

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

{
  inputs,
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
      ayugram-desktop
      wechat-uos
      file-roller
      qbittorrent-enhanced
      overview
    ];
  };
}

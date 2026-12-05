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
    home.packages = with pkgs; [
      ddcutil
      wl-clipboard
      adw-gtk3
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

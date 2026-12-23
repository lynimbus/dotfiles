{ pkgs, ... }:

{
  # Run unpatched FHS ELF binaries (e.g. Android SDK tools) against NixOS libraries.
  programs.nix-ld = {
    enable = true;

    # Extra graphics and audio libraries for prebuilt games and GUI binaries.
    libraries = with pkgs; [
      SDL2
      SDL2_image
      SDL2_mixer
      SDL2_ttf
      libGL
      libGLU
      vulkan-loader
      libxkbcommon
      freetype
      fontconfig
      libpng
      libjpeg
      icu
      sqlite
      libX11
      libXext
      libXrandr
      libXi
      libXcursor
      libpulseaudio
      alsa-lib
    ];
  };

  # Expose PATH via /usr/bin and /bin FUSE mounts for generic shebang scripts.
  services.envfs.enable = true;

  # AppImage runner (steam-run comes from modules/gaming/steam.nix).
  environment.systemPackages = with pkgs; [
    appimage-run
  ];
}

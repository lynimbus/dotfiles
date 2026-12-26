{
  lib,
  pkgs,
  username,
  ...
}:

let
  forApp = desktop: types: lib.genAttrs types (_: [ desktop ]);
in
{
  services.gvfs.enable = true;
  services.avahi.enable = true;

  xdg.terminal-exec = {
    enable = true;
    package = pkgs.xdg-terminal-exec;
    settings.default = [ "com.mitchellh.ghostty.desktop" ];
  };

  xdg.portal = {
    xdgOpenUsePortal = true;
    extraPortals = [
      pkgs.xdg-desktop-portal-gtk
      pkgs.xdg-desktop-portal-umbriel-inhibit
    ];
    # Route Inhibit through the dedicated Umbriel backend first and fall back
    # to GTK so combined SUSPEND | IDLE requests do not fail under Umbriel.
    config = {
      umbriel."org.freedesktop.impl.portal.Inhibit" = lib.mkForce "umbriel-inhibit;gtk";
    };
  };

  systemd.user.services.xdg-desktop-portal = {
    overrideStrategy = "asDropin";
    enableDefaultPath = false;
    after = [
      "xdg-desktop-portal-gtk.service"
    ];
    wants = [
      "xdg-desktop-portal-gtk.service"
    ];
  };

  # What each file type opens with. home-manager renders this into
  # ~/.config/mimeapps.list, so this block is the whole of the default
  # associations.
  home-manager.users.${username} = {
    xdg.mimeApps = {
      enable = true;

      defaultApplications =
        # browseros-neo
        forApp "browserclaw.desktop" [
          "application/xhtml+xml"
          "text/html"
          "x-scheme-handler/http"
          "x-scheme-handler/https"
        ]
        # qbittorrent
        // forApp "org.qbittorrent.qBittorrent.desktop" [
          "application/x-bittorrent"
          "x-scheme-handler/magnet"
        ]
        # haruna: double-clicking a video opens the GUI player; mpv itself is the
        # CLI and keeps its own desktop entry for "Open with".
        // forApp "org.kde.haruna.desktop" [
          "video/mp4"
          "video/mp2t"
          "video/mpeg"
          "video/ogg"
          "video/quicktime"
          "video/vnd.avi"
          "video/webm"
          "video/x-flv"
          "video/x-matroska"
          "video/x-ms-wmv"
          "video/x-msvideo"
        ]
        # luciole
        // forApp "dev.noctalia.luciole.desktop" [ "inode/directory" ]
        # imv: native Wayland image viewer instead of launching Chromium.
        // forApp "imv.desktop" [
          "image/avif"
          "image/bmp"
          "image/gif"
          "image/jpeg"
          "image/jxl"
          "image/png"
          "image/svg+xml"
          "image/tiff"
          "image/webp"
        ]
        # zathura: lightweight keyboard-driven PDF viewer.
        // forApp "org.pwmt.zathura.desktop" [ "application/pdf" ]
        # file-roller: browse/extract/create archives instead of opening folders
        // forApp "org.gnome.FileRoller.desktop" [
          "application/bzip2"
          "application/gzip"
          "application/vnd.ms-cab-compressed"
          "application/vnd.rar"
          "application/x-7z-compressed"
          "application/x-7z-compressed-tar"
          "application/x-archive"
          "application/x-bzip"
          "application/x-bzip-compressed-tar"
          "application/x-cd-image"
          "application/x-compress"
          "application/x-compressed-tar"
          "application/x-cpio"
          "application/x-gzip"
          "application/x-lha"
          "application/x-lz4"
          "application/x-lz4-compressed-tar"
          "application/x-lzip"
          "application/x-lzip-compressed-tar"
          "application/x-lzma"
          "application/x-lzma-compressed-tar"
          "application/x-ms-wim"
          "application/x-rar"
          "application/x-rar-compressed"
          "application/x-tar"
          "application/x-xz"
          "application/x-xz-compressed-tar"
          "application/x-zip"
          "application/x-zip-compressed"
          "application/x-zstd-compressed-tar"
          "application/zip"
          "application/zstd"
        ];
    };
  };
}

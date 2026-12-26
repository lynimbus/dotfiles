{
  inputs,
  pkgs,
  username,
  ...
}:

{
  imports = [
    inputs.noctalia.nixosModules.default
    inputs.noctalia-greeter.nixosModules.default
  ];

  programs.noctalia = {
    enable = true;
    # Home Manager below manages the Noctalia package and configuration.
    package = null;
    recommendedServices.enable = true;
  };

  services.displayManager.noctalia-greeter = {
    enable = true;
    passwordless-sync-users = [ username ];
    settings = {
      session.default = "Umbriel";
      user.default = username;
      appearance = {
        scheme = "Synced";
        theme_mode = "dark";
      };
      cursor = {
        theme = "Adwaita";
        size = 24;
        path = pkgs.adwaita-icon-theme;
      };
      keyboard.layout = "us";
    };
  };

  services.gnome.gnome-keyring.enable = true;

  home-manager.users.${username} =
    {
      config,
      lib,
      liveFiles,
      ...
    }:
    {
      imports = [
        inputs.noctalia.homeModules.default
      ];

      programs.noctalia = {
        enable = true;
        settings = ./config.toml;
      };

      # Runtime tools for the official noctalia/mpvpaper video wallpaper plugin
      # (mpvpaper renders the background layer; socat tracks slideshow state over
      # mpv JSON IPC). noctalia-ipc sends commands directly over Noctalia's Unix
      # socket (~2-6ms) for Umbriel keybindings without spawning the wrapped CLI.
      home.packages = with pkgs; [
        mpvpaper
        socat
        (writeShellApplication {
          name = "noctalia-ipc";
          runtimeInputs = [ socat ];
          text = ''
            printf '%s' "$*" | exec socat -T 2 - "UNIX-CONNECT:''${XDG_RUNTIME_DIR}/noctalia-''${WAYLAND_DISPLAY:-wayland-0}.sock"
          '';
        })
      ];

      dconf.settings."org/gnome/desktop/interface" = {
        gtk-theme = "adw-gtk3";
      };

      xdg.configFile = liveFiles {
        from = "desktop/noctalia/templates";
        into = "noctalia/templates";
        files = [
          "umbriel-gtk"
          "fcitx5-mellow"
        ];
      };

      xdg.dataFile =
        liveFiles {
          from = "desktop/noctalia/plugins";
          into = "noctalia/plugins";
          files = [
            "m3-expressive"
          ];
        }
        // {
          "noctalia/wallpapers".source = ./wallpapers;
        };

      # Seed writable mpvpaper plugin state on first activation so dynamic video
      # wallpapers and 10-minute slideshow rotation start automatically without
      # overriding manual selections made later in the picker.
      home.activation.seedMpvpaperState = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
        state_dir="${config.xdg.stateHome}/noctalia/mpvpaper"
        cache_dir="${config.xdg.cacheHome}/noctalia/mpvpaper"
        assignments_file="$state_dir/assignments.json"
        slideshow_file="$state_dir/slideshow_override.json"
        default_video="${config.xdg.dataHome}/noctalia/wallpapers/riemann.mp4"

        mkdir -p "$state_dir" "$cache_dir"
        if [ ! -s "$assignments_file" ]; then
          printf '{"assignments":{"*":"%s"}}\n' "$default_video" > "$assignments_file"
        fi
        if [ ! -s "$slideshow_file" ]; then
          printf '{"interval":600}\n' > "$slideshow_file"
        fi
      '';
    };
}

{
  inputs,
  lib,
  pkgs,
  username,
  ...
}:

let
  luciolePkg = inputs.luciole.packages.${pkgs.stdenv.hostPlatform.system}.default;
in
{
  # Expose Luciole on the session D-Bus so org.freedesktop.FileManager1
  # activation works across desktop sessions.
  services.dbus.packages = [ luciolePkg ];

  xdg.portal = {
    extraPortals = [ luciolePkg ];
    # Use Luciole's file chooser first and fall back to GTK. Umbriel's module
    # keeps its own portal section, so mkForce overrides only FileChooser.
    config = {
      umbriel."org.freedesktop.impl.portal.FileChooser" = lib.mkForce "luciole;gtk";
    };
  };

  home-manager.users.${username} = {
    imports = [
      inputs.luciole.homeModules.default
    ];

    programs.luciole = {
      enable = true;
      settings = {
        schema_version = 1;
        browser = {
          view_mode = "list";
          show_preview = true;
          use_ssd = true;
        };
      };
    };
  };
}

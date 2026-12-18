{
  inputs,
  pkgs,
  username,
  ...
}:

let
  umbriel = inputs.umbriel.packages.${pkgs.stdenv.hostPlatform.system}.default;
in
{
  imports = [
    inputs.umbriel.nixosModules.default
  ];

  programs.umbriel = {
    enable = true;
    package = umbriel;
  };

  home-manager.users.${username} =
    { liveFiles, ... }:
    {
      imports = [
        inputs.umbriel.homeModules.default
      ];

      programs.umbriel = {
        enable = true;
        package = umbriel;
      };

      xdg.configFile = liveFiles {
        from = "desktop/umbriel/conf";
        into = "umbriel";
        files = [
          "config.toml"
        ];
      };
    };
}

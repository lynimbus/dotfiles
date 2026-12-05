{ inputs, username, ... }:

{
  imports = [
    inputs.umbriel.nixosModules.default
  ];

  programs.umbriel.enable = true;

  home-manager.users.${username} =
    { liveFiles, ... }:
    {
      imports = [
        inputs.umbriel.homeModules.default
      ];

      programs.umbriel.enable = true;

      xdg.configFile = liveFiles {
        from = "desktop/umbriel/conf";
        into = "umbriel";
        files = [
          "config.toml"
        ];
      };
    };
}

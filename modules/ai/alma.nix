{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.alma-nix.homeManagerModules.default
    ];

    programs.alma = {
      enable = true;
      backup.enable = true;
      memory = {
        enable = true;
        cold.obeliskDbPath = "~/.obelisk/obelisk.sqlite";
        mcp.configureAlmaMemory.enable = true;
      };
    };
  };
}

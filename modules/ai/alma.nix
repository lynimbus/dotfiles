{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.alma-nix.homeManagerModules.default
    ];

    programs.alma = {
      enable = true;
      autostart.enable = true;
      backup.enable = true;
      memory.enable = true;
    };
  };
}

{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.obelisk.homeManagerModules.default
    ];

    programs.obelisk.enable = true;
  };
}

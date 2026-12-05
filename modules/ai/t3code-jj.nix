{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.t3code-jj.homeModules.default
    ];

    programs.t3code-jj.enable = true;
  };
}

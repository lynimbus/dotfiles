{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.alma-nix.homeManagerModules.default
    ];

    programs.alma = {
      enable = true;
      backup = {
        enable = true;
        repo = "git@github.com:lynimbus/backup.git";
      };
    };
  };
}

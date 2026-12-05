{ pkgs, username, ... }:

{
  programs.fish.enable = true;
  users.users.${username}.shell = pkgs.fish;

  home-manager.users.${username} = {
    programs.fish = {
      enable = true;

      interactiveShellInit = ''
        set -g fish_greeting ""
        fish_vi_key_bindings
      '';

      shellAliases = {
        la = "eza -a";
        lla = "eza -la --git";
        c = "clear";
        z = "cd";
      };
    };
  };
}

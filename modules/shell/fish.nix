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

      shellAbbrs = {
        ll = "eza -l --git";
        lt = "eza --tree --level=2";
        j = "just";
        jc = "just check";
        js = "just switch";
        jjs = "jj status";
        jjl = "jj log";
        jjd = "jj diff";
        jjc = "jj commit -m";
        jjn = "jj new";
      };
    };
  };
}

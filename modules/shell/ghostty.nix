{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    programs.ghostty = {
      enable = true;

      settings = {
        font-family = "Maple Mono NF CN";
        font-size = 13;

        background-opacity = 0.93;
        background-blur = true;

        window-decoration = "none";
        maximize = true;
        window-padding-x = 8;
        window-padding-y = 6;

        scrollback-limit = 25000000;
        mouse-hide-while-typing = true;
        confirm-close-surface = false;
        shell-integration-features = "no-cursor,sudo,title";

        copy-on-select = "clipboard";
        command = "${pkgs.fish}/bin/fish --login";
      };
    };
  };
}

{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    programs.tmux = {
      enable = true;
      shell = "${pkgs.fish}/bin/fish";
      terminal = "tmux-256color";
      mouse = true;
      keyMode = "vi";
      baseIndex = 1;
      escapeTime = 0;
      historyLimit = 50000;
      focusEvents = true;
      extraConfig = ''
        set -ag terminal-overrides ",xterm-ghostty:RGB,xterm-256color:RGB"
        set -g renumber-windows on
      '';
    };
  };
}

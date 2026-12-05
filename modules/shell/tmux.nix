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
        set -g status-position top
        set -g status-style "bg=default,fg=default"
        set -g status-left "#[bold] #S "
        set -g status-right ""

        # Splits and new windows inherit the active pane directory.
        bind | split-window -h -c "#{pane_current_path}"
        bind - split-window -v -c "#{pane_current_path}"
        bind c new-window -c "#{pane_current_path}"

        # Vi-style pane navigation and resizing.
        bind h select-pane -L
        bind j select-pane -D
        bind k select-pane -U
        bind l select-pane -R
        bind -r H resize-pane -L 5
        bind -r J resize-pane -D 5
        bind -r K resize-pane -U 5
        bind -r L resize-pane -R 5

        # Vi copy mode straight into the Wayland clipboard.
        bind -T copy-mode-vi v send -X begin-selection
        bind -T copy-mode-vi y send -X copy-pipe-and-cancel "wl-copy"
      '';
    };
  };
}

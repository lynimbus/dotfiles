{ username, ... }:

{
  home-manager.users.${username} = {
    programs.starship = {
      enable = true;
      enableFishIntegration = true;
      enableTransience = true;
      settings = {
        add_newline = false;
        format = "$directory$git_branch$git_status$nix_shell$cmd_duration$character";
        directory = {
          truncation_length = 4;
          truncate_to_repo = true;
        };
        git_branch.format = "[$symbol$branch]($style) ";
        git_status.format = "([$all_status$ahead_behind]($style) )";
        nix_shell = {
          format = "[$symbol$state]($style) ";
          symbol = "❄ ";
        };
        cmd_duration = {
          min_time = 2000;
          format = "[$duration]($style) ";
        };
        character = {
          success_symbol = "[❯](bold green)";
          error_symbol = "[❯](bold red)";
          vimcmd_symbol = "[❮](bold blue)";
          vimcmd_replace_one_symbol = "[❮](bold purple)";
          vimcmd_replace_symbol = "[❮](bold purple)";
          vimcmd_visual_symbol = "[❮](bold yellow)";
        };
      };
    };
  };
}

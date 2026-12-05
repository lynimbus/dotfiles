{ username, ... }:

{
  home-manager.users.${username} = {
    programs.atuin = {
      enable = true;
      enableFishIntegration = true;
      settings = {
        auto_sync = false;
        update_check = false;
        style = "compact";
        inline_height = 18;
        search_mode = "fuzzy";
        filter_mode_shell_up_key_binding = "directory";
        enter_accept = true;
        show_help = false;
      };
    };
  };
}

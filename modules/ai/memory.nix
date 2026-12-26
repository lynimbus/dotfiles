{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.agent-memory.homeManagerModules.default
    ];

    programs.agent-memory = {
      enable = true;
      apiUrl = "http://127.0.0.1:3425/v1/chat/completions";
      dreaming.model = "group/all";
      recommender.model = "deepseek-flash";
      backup = {
        enable = true;
        repo = "git@github.com:lynimbus/backup.git";
      };
    };
  };
}

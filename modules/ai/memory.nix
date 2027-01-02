{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.agent-memory.homeManagerModules.default
    ];

    programs.agent-memory = {
      enable = true;
      dreaming = {
        apiUrl = "http://127.0.0.1:3425/v1/chat/completions";
        model = "group/all";
      };
      recommender = {
        apiUrl = "http://127.0.0.1:3425/v1/systemone";
        model = "gemini-decision-2";
        neighborTurns = 1;
      };
      backup = {
        enable = true;
        repo = "git@github.com:lynimbus/backup.git";
      };
      lifelog = {
        enable = true;
        backup = true;
        xiaomi = {
          enable = true;
          interval = "*-*-* *:00:00";
        };
        appleHealth.enable = false;
        desktop.enable = true;
        browser.enable = true;
        almaPlugin.enable = true;
      };
    };
  };
}

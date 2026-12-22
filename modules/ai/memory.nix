{ inputs, username, ... }:

{
  home-manager.users.${username} = {
    imports = [
      inputs.agent-memory.homeManagerModules.default
    ];

    programs.agent-memory = {
      enable = true;
      apiUrl = "http://127.0.0.1:3425/v1/chat/completions";
      apiKey = "magpie";
      dreaming.model = "group/all";
      recommender.model = "deepseek-flash";
    };
  };
}

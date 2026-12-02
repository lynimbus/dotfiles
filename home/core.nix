{ username, homeDirectory, ... }:

{
  home.username = username;
  home.homeDirectory = homeDirectory;
  home.stateVersion = "26.05";

  home.sessionPath = [
    "${homeDirectory}/.local/share/npm/bin"
    "${homeDirectory}/go/bin"
    "${homeDirectory}/.cargo/bin"
  ];

  home.sessionVariables = {
    EDITOR = "hx";
    VISUAL = "hx";
    NPM_CONFIG_PREFIX = "${homeDirectory}/.local/share/npm";
  };
}

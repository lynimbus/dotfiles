{
  pkgs,
  username,
  homeDirectory,
  ...
}:

{
  system.stateVersion = "26.05";

  documentation = {
    nixos.enable = false;
    info.enable = false;
    doc.enable = false;
    # programs.fish enables mandb cache generation by default, which rebuilds
    # the man-cache derivation on every switch; `man <cmd>` still works.
    man.cache.enable = false;
  };

  # Keep generated /etc as a read-only lower layer with a writable upper layer
  # at /.rw-etc/upper so local edits survive reboots and upgrades rewrite only
  # the lower layer.
  system.etc.overlay = {
    enable = true;
    mutable = true;
  };

  time.timeZone = "Asia/Singapore";

  i18n.defaultLocale = "en_SG.UTF-8";
  i18n.supportedLocales = [
    "en_SG.UTF-8/UTF-8"
    "en_US.UTF-8/UTF-8"
    "ja_JP.UTF-8/UTF-8"
    "zh_CN.UTF-8/UTF-8"
  ];

  services.journald.settings.Journal = {
    SystemMaxUse = "500M";
    MaxRetentionSec = "1month";
  };

  environment.systemPackages = with pkgs; [
    curl
    wget
  ];

  home-manager.users.${username} = {
    home.username = username;
    home.homeDirectory = homeDirectory;
    home.stateVersion = "26.05";

    manual.manpages.enable = false;

    home.sessionPath = [
      "${homeDirectory}/.local/share/npm/bin"
      "${homeDirectory}/go/bin"
      "${homeDirectory}/.cargo/bin"
    ];

    home.sessionVariables = {
      NPM_CONFIG_PREFIX = "${homeDirectory}/.local/share/npm";
    };
  };
}

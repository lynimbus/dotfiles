{
  homeDirectory,
  pkgs,
  username,
  ...
}:

{
  home-manager.users.${username} = {
    home.packages = [
      pkgs.paseo
    ];

    # Run the daemon as a user service so spawned agents inherit the user's
    # home directory, ssh-agent socket, and Nix profile PATH.
    systemd.user.services.paseo = {
      Unit = {
        Description = "Paseo - self-hosted daemon for AI coding agents";
        After = [ "ssh-agent.service" ];
      };
      Service = {
        Type = "simple";
        ExecStart = "${pkgs.paseo}/bin/paseo-server";
        Environment = [
          "PASEO_HOME=${homeDirectory}/.paseo"
          "PASEO_LISTEN=127.0.0.1:6767"
        ];
        Restart = "on-failure";
        RestartSec = 5;
        KillSignal = "SIGTERM";
        TimeoutStopSec = 15;
      };
      Install.WantedBy = [ "default.target" ];
    };
  };
}

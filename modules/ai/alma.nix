{ pkgs, username, ... }:

let
  almaBackup = pkgs.writeShellApplication {
    name = "alma-backup";
    runtimeInputs = with pkgs; [
      coreutils
      git
      gnugrep
      openssh
      rsync
      sqlite
      util-linux
    ];
    text = builtins.readFile ./alma-backup.sh;
    meta = {
      description = "Back up Alma memories, skills, config, and SQLite database to lynimbus/backup";
      mainProgram = "alma-backup";
    };
  };
in
{
  home-manager.users.${username} = {
    home.packages = [
      pkgs.alma
      almaBackup
    ];

    xdg.configFile."autostart/com.yetone.alma.desktop" = {
      force = true;
      text = ''
        [Desktop Entry]
        Type=Application
        Name=Alma
        Exec="${pkgs.alma}/bin/alma-desktop" --mygo-opened-at-login
        Terminal=false
        X-GNOME-Autostart-enabled=true
      '';
    };

    systemd.user.services.alma-backup = {
      Unit = {
        Description = "Back up Alma data to lynimbus/backup";
        After = [ "network-online.target" ];
        StartLimitIntervalSec = "2h";
        StartLimitBurst = 3;
      };
      Service = {
        Type = "oneshot";
        ExecStart = "${almaBackup}/bin/alma-backup";
        Restart = "on-failure";
        RestartSec = "10min";
      };
    };

    systemd.user.timers.alma-backup = {
      Unit.Description = "Daily backup of Alma data to lynimbus/backup";
      Timer = {
        OnCalendar = "*-*-* 04:30:00";
        Persistent = true;
        RandomizedDelaySec = "10min";
        AccuracySec = "1m";
      };
      Install.WantedBy = [ "timers.target" ];
    };
  };
}

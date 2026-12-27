{
  lib,
  pkgs,
  username,
  ...
}:

let
  hourlyChime = pkgs.writeShellApplication {
    name = "hourly-chime";
    runtimeInputs = with pkgs; [
      coreutils
      libnotify
      pipewire
    ];
    text = ''
      notify-send \
        --app-name=hourly-chime \
        --icon=clock \
        "Hourly chime" "$(date +%H:%M)"
      exec pw-play \
        ${pkgs.sound-theme-freedesktop}/share/sounds/freedesktop/stereo/complete.oga
    '';
  };
in
{
  home-manager.users.${username} = {
    systemd.user.services.hourly-chime = {
      Unit.Description = "Hourly chime notification and sound";
      Service = {
        Type = "oneshot";
        ExecStart = "${lib.getExe hourlyChime}";
      };
    };

    systemd.user.timers.hourly-chime = {
      Unit.Description = "Fires the hourly chime at every full hour";
      Timer = {
        OnCalendar = "*-*-* 08..23:00:00";
        AccuracySec = "1s";
      };
      Install.WantedBy = [ "timers.target" ];
    };
  };
}

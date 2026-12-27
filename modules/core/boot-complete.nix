{
  config,
  lib,
  pkgs,
  ...
}:

let
  cfg = config.boot.loader.systemd-boot.bootCounting.enable;

  # A generation that reaches boot-complete.target gets marked good and its
  # boot counter removed. Everything in this file exists to make that depend on
  # the machine actually being usable.
  check = pkgs.writeShellApplication {
    name = "boot-complete-check";
    runtimeInputs = [
      pkgs.coreutils
      pkgs.systemd
    ];
    text = ''
      # Wait for a DRM GPU device and the greetd display manager before marking
      # this generation good; greetd runs Noctalia Greeter on tty1.
      for _ in $(seq 60); do
        if ls /dev/dri/card* > /dev/null 2>&1 \
          && systemctl is-active --quiet greetd.service
        then
          exit 0
        fi

        sleep 1
      done

      echo "boot-complete check failed: no DRM card or greetd is not active" >&2
      ls -l /dev/dri >&2 || true
      systemctl status greetd.service --no-pager >&2 || true
      exit 1
    '';
  };

  blessBootCondition = pkgs.writeShellApplication {
    name = "bless-boot-condition";
    runtimeInputs = [
      pkgs.coreutils
      pkgs.gnused
    ];
    text = ''
      countPath=/sys/firmware/efi/efivars/LoaderBootCountPath-4a67b082-0a4c-41cf-b6c7-440b29bb8c4f
      [ -r "$countPath" ] || exit 1
      # Four bytes of EFI attributes, then a NUL-terminated path with `\'.
      entry=$(tail -c +5 "$countPath" | tr -d '\0' | sed 's|\\|/|g')
      [ -e "${config.boot.loader.efi.efiSysMountPoint}$entry" ]
    '';
  };
in
{
  config = lib.mkIf cfg {
    systemd.services.boot-complete-check = {
      description = "Require a GPU device and a login prompt before blessing this generation";

      requiredBy = [ "boot-complete.target" ];
      before = [ "boot-complete.target" ];

      # Default dependencies would order this after multi-user.target, which is
      # ordered after boot-complete.target, so the check would never gate the
      # blessing. The retry loop covers the units that start in parallel.
      unitConfig.DefaultDependencies = false;

      # A switch must not restart this: restarting it bounces
      # boot-complete.target, which pulls systemd-bless-boot.service back up
      # to bless the boot that already finished. If the entry of the running
      # generation was since pruned from the ESP (configurationLimit), the
      # blessing fails and aborts the whole switch.
      restartIfChanged = false;

      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        ExecStart = "${lib.getExe check}";
        TimeoutStartSec = "90s";
      };
    };

    # A switch that reactivates sysinit units re-reaches boot-complete.target,
    # which re-runs this unit. `systemd-bless-boot good` renames the counter
    # file systemd-boot named in LoaderBootCountPath away, so on every run
    # after the first it exits 1 ("Can't find boot counter source file"), as it
    # also does when configurationLimit pruned the running entry.
    # switch-to-configuration turns any failed unit into a failed switch. Skip
    # when the counter file is gone: there is nothing left to bless.
    systemd.services.systemd-bless-boot.serviceConfig.ExecCondition =
      "${lib.getExe blessBootCondition}";
  };
}

{
  config,
  lib,
  pkgs,
  username,
  ...
}:

let
  cfg = config.services.sing-box;
in
{
  # Process-based routing rules (find_process in /etc/sing-box/*.json) require
  # CAP_SYS_PTRACE and CAP_DAC_READ_SEARCH to inspect /proc/<pid> entries for
  # other users. Keep both disabled by default while preserving systemd
  # sandboxing (NoNewPrivileges, ProtectHome, ProtectSystem, PrivateTmp,
  # ReadOnlyPaths) from pkgs/sing-box.nix.
  options.services.sing-box.enableFindProcess = lib.mkEnableOption "sing-box find_process";

  config = {
    # pkgs.sing-box comes from overlay.nix (pkgs/sing-box.nix, upstream prerelease
    # binaries with libcronet.so and the systemd/dbus/polkit assets NixOS expects).
    # Leaving settings empty makes services.sing-box read /etc/sing-box/*.json
    # instead of generating /run/sing-box/config.json, so the configuration stays
    # outside the Nix store and out of git via the mutable /etc overlay
    # (modules/core/base.nix).
    services.sing-box.enable = true;

    # Skip starting when /etc/sing-box has no config yet (e.g. on first switch
    # before config.json is placed there) rather than crash-looping.
    systemd.services.sing-box = {
      unitConfig.ConditionDirectoryNotEmpty = "/etc/sing-box";
      serviceConfig = lib.mkIf cfg.enableFindProcess {
        CapabilityBoundingSet = [
          "CAP_SYS_PTRACE"
          "CAP_DAC_READ_SEARCH"
        ];
        AmbientCapabilities = [
          "CAP_SYS_PTRACE"
          "CAP_DAC_READ_SEARCH"
        ];
      };
    };

    home-manager.users.${username} = {
      home.packages = [ pkgs.sing-box ];
    };
  };
}

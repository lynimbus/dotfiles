{
  pkgs,
  username,
  ...
}:

let
  ownedSettings = (pkgs.formats.json { }).generate "pi-owned-settings.json" {
    quietStartup = "header";
    defaultTools = [
      "+codemode"
    ];
    packages = [
      "npm:@juicesharp/rpiv-ask-user-question"
      "npm:@chensl/pi-unified-exec"
      "npm:@aliou/pi-processes"
      "npm:@ff-labs/pi-fff"
      "npm:pi-web-access"
      "npm:pi-autoresearch"
    ];
  };
in
{
  home-manager.users.${username} =
    { lib, ... }:
    {
      # pi (from the upstream flake) keeps settings, sessions, extensions, and npm
      # packages in ~/.pi/agent.
      home.packages = [
        pkgs.pi
      ];

      # Upstream pi is store-managed, so suppress npm update checks at startup.
      home.sessionVariables.PI_SKIP_VERSION_CHECK = "1";

      home.activation.piSettingsMerge = lib.hm.dag.entryAfter [ "writeBoundary" ] ''
        (
          target="$HOME/.pi/agent/settings.json"
          dir="$(dirname "$target")"
          merged="$(mktemp)"
          trap 'rm -f "$merged"' EXIT
          if [ -f "$target" ]; then
            ${lib.getExe pkgs.jq} -s '.[0] * .[1]' "$target" "${ownedSettings}" > "$merged"
          else
            cp -f "${ownedSettings}" "$merged"
          fi
          if [ ! -f "$target" ] || ! cmp -s "$merged" "$target"; then
            $DRY_RUN_CMD install -d -m 0700 "$dir"
            $DRY_RUN_CMD install -m 0600 "$merged" "$target"
          else
            $DRY_RUN_CMD chmod 0700 "$dir"
            $DRY_RUN_CMD chmod 0600 "$target"
          fi
        )
      '';
    };
}

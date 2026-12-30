# Impure wrapper around mk-data.nix used by `just snapshot` (with
# OVERVIEW_INCLUDE_ICONS=false) and the live Refresh button in the overview
# desktop app.
let
  flake = builtins.getFlake (toString ../..);
  includeIcons =
    !(builtins.elem (builtins.getEnv "OVERVIEW_INCLUDE_ICONS") [
      "0"
      "false"
    ]);
in
import ./mk-data.nix {
  self = flake;
  inherit (flake) inputs;
  inherit includeIcons;
}

# Impure wrapper around mk-data.nix used by `just snapshot` and the live Refresh
# button in the overview desktop app.
let
  flake = builtins.getFlake (toString ../..);
in
import ./mk-data.nix {
  self = flake;
  inherit (flake) inputs;
  includeIcons = true;
}

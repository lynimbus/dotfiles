# Thin impure wrapper around mk-data.nix for `just snapshot` and live refresh
# in pkgs/overview/data.go (`nix eval --json -f pkgs/overview/data.nix`).
let
  flake = builtins.getFlake (toString ../..);
in
import ./mk-data.nix {
  self = flake;
  inputs = flake.inputs;
}

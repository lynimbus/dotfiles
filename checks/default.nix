{
  self,
  inputs,
  pkgs,
  lib,
  system,
  hostname,
  username,
}:

let
  helpers = import ./lib.nix {
    inherit self pkgs lib;
  };

  moduleWiring = import ./module-wiring.nix {
    inherit
      self
      inputs
      pkgs
      lib
      hostname
      username
      helpers
      ;
  };
in
{
  formatting = pkgs.runCommandLocal "check-formatting" { nativeBuildInputs = [ pkgs.nixfmt ]; } ''
    find ${self} -name '*.nix' -print0 | xargs -0 nixfmt --check
    touch $out
  '';

  deadnix = pkgs.runCommandLocal "check-deadnix" { nativeBuildInputs = [ pkgs.deadnix ]; } ''
    deadnix --fail ${self}
    touch $out
  '';

  shellcheck = pkgs.runCommandLocal "check-shellcheck" { nativeBuildInputs = [ pkgs.shellcheck ]; } ''
    cd ${self}
    find scripts pkgs modules -name '*.sh' -print0 | xargs -0 shellcheck
    touch $out
  '';

  scripts-tests =
    pkgs.runCommandLocal "check-scripts-tests"
      {
        nativeBuildInputs = [
          pkgs.jq
          pkgs.perl
        ];
      }
      ''
        bash ${self}/checks/scripts-tests.sh ${self}
        touch $out
      '';

  pkg-invariants = import ./pkg-invariants.nix {
    inherit
      self
      lib
      system
      helpers
      ;
  };

  repo-hygiene = import ./repo-hygiene.nix {
    inherit
      self
      lib
      username
      helpers
      moduleWiring
      ;
  };

  overview = pkgs.overview;
  fcitx5-hymt-translate = pkgs.fcitx5-hymt-translate;
}

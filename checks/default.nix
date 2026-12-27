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

  nixSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.fileFilter (file: file.hasExt "nix") ../.;
  };

  shSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      (lib.fileset.fileFilter (file: file.hasExt "sh") ../scripts)
      (lib.fileset.fileFilter (file: file.hasExt "sh") ../pkgs)
      (lib.fileset.fileFilter (file: file.hasExt "sh") ../modules)
      ../.githooks/pre-commit
    ];
  };
in
{
  formatting = pkgs.runCommandLocal "check-formatting" { nativeBuildInputs = [ pkgs.nixfmt ]; } ''
    find ${nixSrc} -name '*.nix' -print0 | xargs -0 nixfmt --check
    touch $out
  '';

  deadnix = pkgs.runCommandLocal "check-deadnix" { nativeBuildInputs = [ pkgs.deadnix ]; } ''
    deadnix --fail ${nixSrc}
    touch $out
  '';

  shellcheck = pkgs.runCommandLocal "check-shellcheck" { nativeBuildInputs = [ pkgs.shellcheck ]; } ''
    cd ${shSrc}
    { find . -type f -name '*.sh' -print0; printf '%s\0' .githooks/pre-commit; } | xargs -0 -r shellcheck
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

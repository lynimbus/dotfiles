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

  gofmt = pkgs.runCommandLocal "check-gofmt" { nativeBuildInputs = [ pkgs.go ]; } ''
    cd ${self}
    unformatted=$(find pkgs/overview -name '*.go' -print0 | xargs -0 gofmt -l)
    if [ -n "$unformatted" ]; then
      echo "Go files need gofmt:" >&2
      printf '%s\n' "$unformatted" >&2
      exit 1
    fi
    touch $out
  '';

  clang-format =
    pkgs.runCommandLocal "check-clang-format" { nativeBuildInputs = [ pkgs.clang-tools ]; }
      ''
        cd ${self}
        find pkgs/fcitx5-hymt-translate \( -name '*.cpp' -o -name '*.h' \) -print0 \
          | xargs -0 clang-format --style=file --dry-run --Werror
        touch $out
      '';

  yamllint = pkgs.runCommandLocal "check-yamllint" { nativeBuildInputs = [ pkgs.yamllint ]; } ''
    cd ${self}
    find . \( -name '*.yaml' -o -name '*.yml' \) -print0 \
      | xargs -0 -r yamllint --strict -d relaxed
    touch $out
  '';

  overview-snapshot = import ./overview-snapshot.nix {
    inherit
      self
      inputs
      lib
      helpers
      ;
  };

  nixos-eval = import ./nixos-eval.nix {
    inherit
      self
      hostname
      username
      helpers
      ;
  };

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

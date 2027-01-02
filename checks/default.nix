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
      (lib.fileset.fileFilter (file: file.hasExt "sh") ../checks)
      ../.githooks/pre-commit
    ];
  };

  scriptsTestsSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ./scripts-tests.sh
      ../scripts/lib.sh
      ../scripts/bump-packages.sh
    ];
  };

  umbrielGtkHooksSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      ../scripts/test-umbriel-gtk-input-hooks.sh
      ../modules/desktop/noctalia/templates/umbriel-gtk
    ];
  };

  goSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      (lib.fileset.fileFilter (file: file.hasExt "go") ../pkgs/overview)
      (lib.fileset.fileFilter (file: file.hasExt "go") ../pkgs/xdg-desktop-portal-umbriel-inhibit)
    ];
  };

  cppSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.unions [
      (lib.fileset.fileFilter (file: file.hasExt "cpp" || file.hasExt "h") ../pkgs/fcitx5-hymt-translate)
      ../pkgs/fcitx5-hymt-translate/.clang-format
    ];
  };

  yamlSrc = lib.fileset.toSource {
    root = ../.;
    fileset = lib.fileset.fileFilter (file: file.hasExt "yaml" || file.hasExt "yml") ../.;
  };
in
{
  formatting = pkgs.runCommandLocal "check-formatting" { nativeBuildInputs = [ pkgs.nixfmt ]; } ''
    find ${nixSrc} -name '*.nix' -print0 | xargs -0 nixfmt --check
    touch $out
  '';

  deadnix = pkgs.runCommandLocal "check-deadnix" { nativeBuildInputs = [ pkgs.deadnix ]; } ''
    deadnix --fail --exclude ${nixSrc}/pkgs/_sources/generated.nix ${nixSrc}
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
        bash ${scriptsTestsSrc}/checks/scripts-tests.sh ${scriptsTestsSrc}
        touch $out
      '';

  umbriel-gtk-input-hooks-tests = pkgs.runCommandLocal "check-umbriel-gtk-input-hooks-tests" { } ''
    bash ${umbrielGtkHooksSrc}/scripts/test-umbriel-gtk-input-hooks.sh
    touch $out
  '';

  gofmt = pkgs.runCommandLocal "check-gofmt" { nativeBuildInputs = [ pkgs.go ]; } ''
    cd ${goSrc}
    unformatted=$(find pkgs/overview pkgs/xdg-desktop-portal-umbriel-inhibit -name '*.go' -print0 | xargs -0 gofmt -l)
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
        cd ${cppSrc}
        find pkgs/fcitx5-hymt-translate \( -name '*.cpp' -o -name '*.h' \) -print0 \
          | xargs -0 clang-format --style=file --dry-run --Werror
        touch $out
      '';

  yamllint = pkgs.runCommandLocal "check-yamllint" { nativeBuildInputs = [ pkgs.yamllint ]; } ''
    cd ${yamlSrc}
    find . \( -name '*.yaml' -o -name '*.yml' \) -print0 \
      | xargs -0 -r yamllint --strict -d '{extends: relaxed, rules: {line-length: disable}}'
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
  xdg-desktop-portal-umbriel-inhibit = pkgs.xdg-desktop-portal-umbriel-inhibit;
}

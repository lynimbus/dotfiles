{
  lib,
  repoRoot,
  buildMyGoApp,
  makeDesktopItem,
  copyDesktopItems,
  fontconfig,
  gtk3,
  libglvnd,
  wayland,
}:

let
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./overview;
    fileset = lib.fileset.unions [
      ./overview/go.mod
      ./overview/go.sum
      ./overview/snapshot.json
      ./overview/icon.svg
      ./overview/i18n
      (lib.fileset.fileFilter (file: file.hasExt "go") ./overview)
    ];
  };
in
buildMyGoApp {
  pname = "overview";
  inherit
    version
    src
    ;
  vendorHash = "sha256-DlKieXNAf4JeXL9Ng6zwDMt65W/D3qqo7HgxYpAoKXY=";
  packageName = "Overview";
  packageIdentifier = "dev.lynimbus.overview";
  extraLdflags = [
    "-X main.appVersion=${version}"
    "-X main.defaultRepoRoot=${repoRoot}"
  ];
  extraRuntimeLibs = [
    libglvnd
    wayland
  ];
  extraNativeBuildInputs = [ copyDesktopItems ];

  # Headless ui.NewTester unit tests run with real Pango/Cairo text shaping
  # during the build so layout and overflow regressions are caught immediately.
  doCheck = true;
  preCheck = ''
    export FONTCONFIG_FILE="${fontconfig.out}/etc/fonts/fonts.conf"
    export XDG_CACHE_HOME="$TMPDIR/cache"
    export XDG_CONFIG_HOME="$TMPDIR/config"
    mkdir -p "$XDG_CACHE_HOME" "$XDG_CONFIG_HOME"
    go vet ./...
  '';

  desktopItems = [
    (makeDesktopItem {
      name = "overview";
      desktopName = "Overview";
      genericName = "NixOS Flake Overview";
      comment = "Inspect what this NixOS flake installs and configures";
      exec = "overview";
      icon = "overview";
      terminal = false;
      categories = [
        "System"
        "Settings"
        "Utility"
      ];
    })
  ];

  postInstall = ''
    mkdir -p $out/lib/overview
    mv $out/bin/overview $out/lib/overview/overview
    install -Dm644 ${src}/icon.svg $out/share/icons/hicolor/scalable/apps/overview.svg
    gappsWrapperArgs+=(
      --suffix PATH : "${lib.makeBinPath [ (lib.getBin gtk3) ]}"
    )
  '';

  displaySmokeCheck = true;
  postInstallCheck = ''
    ver=$($out/bin/overview --version)
    case "$ver" in
      "overview ${version}") ;;
      *)
        echo "unexpected --version output: $ver" >&2
        exit 1
        ;;
    esac
  '';

  passthru.bump = null;

  meta = {
    description = "Native MyGo desktop app that inspects what this NixOS flake installs and configures";
    license = lib.licenses.mit;
    mainProgram = "overview";
    platforms = [ "x86_64-linux" ];
  };
}

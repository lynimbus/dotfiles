{
  lib,
  stdenvNoCC,
  callPackage,
  electron,
  jq,
  copyDesktopItems,
  makeDesktopItem,
  makeShellWrapper,
  # Source and version are managed by nvfetcher (pkgs/nvfetcher.toml ->
  # pkgs/_sources/generated.nix).
}:

let
  source = (callPackage ./_sources/generated.nix { }).oopz;
  version = lib.removePrefix "v" source.version;
in
stdenvNoCC.mkDerivation {
  pname = "oopz";
  inherit version;

  # Upstream ships an Electron shell around https://web.oopz.cn/: main.js opens
  # that page and nothing is compiled. The AppImage and deb assets are the same
  # shell with Electron 45 bundled in, which would add ~100MB and a second copy
  # of Chromium to patch; this package runs the nixpkgs runtime instead.
  inherit (source) src;

  dontConfigure = true;
  dontBuild = true;

  nativeBuildInputs = [
    copyDesktopItems
    makeShellWrapper
  ];

  desktopItems = [
    (makeDesktopItem {
      name = "oopz";
      desktopName = "Oopz";
      genericName = "Voice Chat";
      comment = "Free online voice chat platform";
      exec = "oopz %U";
      icon = "oopz";
      terminal = false;
      categories = [
        "Network"
        "Chat"
      ];
      # main.js sets no app name, so Electron derives WM_CLASS from the
      # package.json name field.
      startupWMClass = "oopz-electron";
    })
  ];

  installPhase = ''
    runHook preInstall

    mkdir -p $out/share/oopz
    install -m644 main.js package.json icon.png $out/share/oopz
    install -Dm644 icon.png $out/share/icons/hicolor/256x256/apps/oopz.png

    runHook postInstall
  '';

  postFixup = ''
    makeShellWrapper ${lib.getExe electron} $out/bin/oopz \
      --add-flags "$out/share/oopz/main.js" \
      --set-default ELECTRON_OZONE_PLATFORM_HINT auto
  '';

  # versionCheckHook cannot be used here: the shell ignores --version and opens a
  # window. The bundled package.json is where the release states its version,
  # and it is what a stale or mislabelled tag gets wrong, so read it from there.
  doInstallCheck = true;
  nativeInstallCheckInputs = [ jq ];
  installCheckPhase = ''
    runHook preInstallCheck

    bundled="$(jq -r .version $out/share/oopz/package.json)"
    if [ "$bundled" != "v${version}" ]; then
      echo "the tag bundles $bundled, not v${version}" >&2
      exit 1
    fi

    runHook postInstallCheck
  '';

  # Managed by nvfetcher (pkgs/nvfetcher.toml), not nix-update.
  passthru.bump = null;

  meta = {
    description = "Electron shell for the OOPZ voice chat web client";
    homepage = "https://web.oopz.cn/";
    changelog = "https://github.com/miaoermua/oopz-electron/releases/tag/v${version}";
    downloadPage = "https://github.com/miaoermua/oopz-electron/releases";
    license = lib.licenses.mit;
    platforms = lib.platforms.linux;
    mainProgram = "oopz";
  };
}

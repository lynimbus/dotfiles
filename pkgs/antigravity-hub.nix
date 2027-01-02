{
  lib,
  stdenv,
  callPackage,
  alsa-lib,
  asar,
  at-spi2-atk,
  at-spi2-core,
  atk,
  autoPatchelfHook,
  cairo,
  copyDesktopItems,
  cups,
  dbus,
  expat,
  glib,
  gsettings-desktop-schemas,
  gtk3,
  jq,
  libGL,
  libgbm,
  libnotify,
  libpulseaudio,
  libsecret,
  libx11,
  libxcb,
  libxcomposite,
  libxdamage,
  libxext,
  libxfixes,
  libxkbcommon,
  libxrandr,
  makeDesktopItem,
  makeShellWrapper,
  nspr,
  nss,
  pango,
  pipewire,
  systemdLibs,
  wrapGAppsHook3,
  # Source, version, and buildId are managed by nvfetcher (pkgs/nvfetcher.toml
  # -> pkgs/_sources/generated.nix), which reads Google's update manifest as
  # `${version}-${buildId}` because the download directory carries a build id
  # that upstream renumbers on every upload.
  #
  # nixpkgs carries this package too, but its release pin trails upstream's: on
  # 2026-11-16 nixpkgs still held 2.29.0 while the app was on 2.32.1, and the
  # bump for it was sitting unmerged in NixOS/nixpkgs#587894. overlay.nix
  # replaces the nixpkgs attribute in place.
}:

let
  source = (callPackage ./_sources/generated.nix { }).antigravity-hub;
  parts = builtins.match "^([^-]+)-([0-9]+)$" source.version;
  version =
    if parts != null then
      builtins.elemAt parts 0
    else
      throw "antigravity-hub: unexpected nvfetcher version '${source.version}'";
  buildId = builtins.elemAt parts 1;
in
stdenv.mkDerivation {
  pname = "antigravity-hub";
  inherit version;
  inherit (source) src;

  __structuredAttrs = true;
  strictDeps = true;

  nativeBuildInputs = [
    asar
    autoPatchelfHook
    copyDesktopItems
    makeShellWrapper
    wrapGAppsHook3
  ];

  buildInputs = [
    alsa-lib
    at-spi2-atk
    at-spi2-core
    atk
    cairo
    cups
    dbus
    expat
    glib
    gsettings-desktop-schemas
    gtk3
    libgbm
    libx11
    libxcb
    libxcomposite
    libxdamage
    libxext
    libxfixes
    libxkbcommon
    libxrandr
    nspr
    nss
    pango
    systemdLibs
  ];

  # Loaded with dlopen() by the main binary, so autoPatchelfHook cannot discover them.
  runtimeDependencies = map lib.getLib [
    libnotify
    libpulseaudio
    libsecret
    pipewire
  ];
  # The bundled ANGLE libraries (libEGL.so, libGLESv2.so) dlopen() the system GL
  # libraries. runtimeDependencies only applies to executables, so extend the
  # RUNPATH of every patched ELF file instead.
  appendRunpaths = [ "${lib.getLib libGL}/lib" ];

  # The wrapper is created in postFixup to add the Wayland flags.
  dontWrapGApps = true;

  desktopItems = [
    (makeDesktopItem {
      name = "antigravity-hub";
      desktopName = "Antigravity";
      comment = "Manage multiple autonomous agents across independent projects";
      exec = "antigravity %U";
      icon = "antigravity";
      categories = [ "Development" ];
      mimeTypes = [ "x-scheme-handler/antigravity" ];
      startupWMClass = "antigravity";
    })
  ];

  installPhase = ''
    runHook preInstall

    mkdir -p $out/share/antigravity
    cp -r . $out/share/antigravity

    asar extract-file resources/app.asar icon.png
    install -Dm644 icon.png $out/share/icons/hicolor/512x512/apps/antigravity.png

    runHook postInstall
  '';

  # wrapGAppsHook3 provides makeBinaryWrapper, which cannot expand the shell
  # variables in --add-flags, hence makeShellWrapper. Upstream ships the binary
  # as antigravity-app since 2.42.0.
  postFixup = ''
    makeShellWrapper $out/share/antigravity/antigravity-app $out/bin/antigravity \
      "''${gappsWrapperArgs[@]}" \
      --add-flags "\''${NIXOS_OZONE_WL:+\''${WAYLAND_DISPLAY:+--ozone-platform-hint=auto --enable-features=WaylandWindowDecorations}}"
  '';

  # versionCheckHook cannot be used here: the binary ignores --version and opens
  # a window instead. The bundle's own package.json is where the release states
  # its version, and it is the one thing a stale or mislabelled upload gets
  # wrong, so the check reads it out of app.asar. --build in passthru.bump is
  # what runs it as part of a bump rather than at switch time.
  doInstallCheck = true;
  nativeInstallCheckInputs = [ jq ];
  installCheckPhase = ''
    runHook preInstallCheck

    asar extract-file $out/share/antigravity/resources/app.asar package.json
    bundled="$(jq -r .version package.json)"
    if [ "$bundled" != "$version" ]; then
      echo "the upload is $bundled, not $version" >&2
      exit 1
    fi

    runHook postInstallCheck
  '';

  passthru = {
    inherit buildId;
    # Managed by nvfetcher (pkgs/nvfetcher.toml), not nix-update.
    bump = null;
  };

  meta = {
    description = "Desktop environment for managing multiple autonomous agents across independent projects";
    homepage = "https://antigravity.google";
    changelog = "https://antigravity.google/changelog";
    downloadPage = "https://antigravity.google/download";
    license = lib.licenses.unfree;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
    platforms = [ "x86_64-linux" ];
    mainProgram = "antigravity";
  };
}

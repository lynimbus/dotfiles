# Shared builder for native Go desktop applications using github.com/egoist/mygo.
# Packages keep their own version/hash parameters and meta attrset so nix-update
# sees meta.position inside pkgs/<name>.nix.
{
  lib,
  buildGoModule,
  autoPatchelfHook,
  imagemagick,
  makeWrapper,
  wrapGAppsHook3,
  wrapGAppsHook4,
  alsa-lib,
  at-spi2-atk,
  at-spi2-core,
  cairo,
  fontconfig,
  freetype,
  gdk-pixbuf,
  glib,
  glib-networking,
  gtk-layer-shell,
  gtk3,
  gtk4,
  gtk4-layer-shell,
  harfbuzz,
  hicolor-icon-theme,
  libayatana-appindicator,
  libepoxy,
  libpulseaudio,
  libsecret,
  libx11,
  libxtst,
  pango,
  shared-mime-info,
  webkitgtk_4_1,
  webkitgtk_6_0,
}:

let
  # MyGo loads GTK, WebKit, audio, and tray libraries via purego/dlopen rather
  # than DT_NEEDED, so they must live on the binary's rpath via runtimeDependencies.
  # GTK 3 and GTK 4 expose different sonames, layer-shell variants, and WebKit
  # ABIs, so each app picks one generation with useGtk4.
  runtimeLibsFor =
    useGtk4:
    map lib.getLib (
      [
        alsa-lib
        at-spi2-core
        cairo
        fontconfig
        freetype
        gdk-pixbuf
        glib
        glib-networking
        harfbuzz
        hicolor-icon-theme
        libayatana-appindicator
        libepoxy
        libpulseaudio
        libsecret
        libx11
        libxtst
        pango
        shared-mime-info
      ]
      ++ (
        if useGtk4 then
          [
            gtk4
            gtk4-layer-shell
            webkitgtk_6_0
          ]
        else
          [
            at-spi2-atk
            gtk-layer-shell
            gtk3
            webkitgtk_4_1
          ]
      )
    );
in
{
  pname,
  version,
  src,
  vendorHash,
  packageName,
  packageIdentifier,
  subPackages ? [ "." ],
  extraLdflags ? [ ],
  useGtk4 ? false,
  runtimeLibs ? runtimeLibsFor useGtk4,
  extraRuntimeLibs ? [ ],
  extraNativeBuildInputs ? [ ],
  preCheck ? "",
  tarball ? null,
  tarballResources ? [ ],
  displaySmokeCheck ? false,
  passthru ? { },
  ...
}@args:
let
  allRuntimeLibs = runtimeLibs ++ map lib.getLib extraRuntimeLibs;

  quotedPackageName =
    if lib.hasInfix " " packageName then
      "-X 'github.com/egoist/mygo.packageName=${packageName}'"
    else
      "-X github.com/egoist/mygo.packageName=${packageName}";

  passthroughArgs = builtins.removeAttrs args [
    "packageName"
    "packageIdentifier"
    "extraLdflags"
    "useGtk4"
    "runtimeLibs"
    "extraRuntimeLibs"
    "extraNativeBuildInputs"
    "preCheck"
    "tarball"
    "tarballResources"
    "displaySmokeCheck"
    "passthru"
  ];

  tarballCopyArgs = lib.concatMapStringsSep " " (
    r: ''"$TMPDIR"/${lib.escapeShellArg r}''
  ) tarballResources;

  wrapGAppsHook = if useGtk4 then wrapGAppsHook4 else wrapGAppsHook3;
in
buildGoModule (
  {
    inherit
      pname
      version
      src
      vendorHash
      subPackages
      ;

    # Plain `go build` without feed/signing-key flags disables MyGo's self-updater
    # while preserving upstream's production config and data directory names.
    ldflags = [
      "-s"
      "-w"
      "-X github.com/egoist/mygo.production=1"
      quotedPackageName
      "-X github.com/egoist/mygo.packageVersion=${version}"
      "-X github.com/egoist/mygo.packageIdentifier=${packageIdentifier}"
    ]
    ++ extraLdflags;

    nativeBuildInputs = [
      autoPatchelfHook
      makeWrapper
      wrapGAppsHook
    ]
    ++ lib.optional (tarball != null) imagemagick
    ++ extraNativeBuildInputs;

    buildInputs = allRuntimeLibs;
    runtimeDependencies = allRuntimeLibs;

    # Wrap the executable in $out/lib/<pname>/<pname> so sibling assets stay
    # next to the real binary while $out/bin/<pname> carries GTK/GIO env vars.
    dontWrapGApps = true;

    preFixup = ''
      makeWrapper $out/lib/${pname}/${pname} $out/bin/${pname} "''${gappsWrapperArgs[@]}"
    '';

    passthru =
      lib.optionalAttrs (tarball != null) {
        inherit tarball;
        bump = [
          "--custom-dep"
          "tarball"
          "--build"
        ];
      }
      // passthru;
  }
  // lib.optionalAttrs (tarball != null) {
    installPhase = ''
      runHook preInstall

      tar xf ${tarball} -C "$TMPDIR"

      mkdir -p $out/lib/${pname}
      install -Dm755 $GOPATH/bin/${pname} $out/lib/${pname}/${pname}
      ${lib.optionalString (tarballResources != [ ]) ''
        cp -r ${tarballCopyArgs} $out/lib/${pname}/
      ''}

      install -Dm644 "$TMPDIR"/${pname}.png $out/share/icons/hicolor/1024x1024/apps/${pname}.png
      for size in 512 256; do
        magick "$TMPDIR"/${pname}.png -resize "''${size}x''${size}" "${pname}-''${size}.png"
        install -Dm644 "${pname}-''${size}.png" "$out/share/icons/hicolor/''${size}x''${size}/apps/${pname}.png"
      done

      install -Dm644 "$TMPDIR"/${pname}.desktop $out/share/applications/${pname}.desktop
      install -Dm644 ${src}/LICENSE $out/share/licenses/${pname}/LICENSE

      runHook postInstall
    '';
  }
  // lib.optionalAttrs displaySmokeCheck {
    doInstallCheck = true;
    installCheckPhase = ''
      runHook preInstallCheck

      output=$(env -u DISPLAY -u WAYLAND_DISPLAY $out/bin/${pname} 2>&1 || true)
      case "$output" in
        *"cannot open display"*) ;;
        *)
          echo "${pname} did not start: $output" >&2
          exit 1
          ;;
      esac

      runHook postInstallCheck
    '';
  }
  // lib.optionalAttrs (args.doCheck or true) {
    preCheck = ''
      export LD_LIBRARY_PATH="${lib.makeLibraryPath allRuntimeLibs}''${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
    ''
    + preCheck;
  }
  // lib.optionalAttrs (!(args.doCheck or true) && preCheck != "") {
    inherit preCheck;
  }
  // passthroughArgs
)

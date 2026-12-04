{
  lib,
  stdenv,
  fetchurl,
  adwaita-icon-theme,
  alsa-lib,
  at-spi2-atk,
  at-spi2-core,
  atk,
  autoPatchelfHook,
  cairo,
  copyDesktopItems,
  cups,
  dbus,
  dpkg,
  expat,
  git,
  glib,
  gsettings-desktop-schemas,
  gtk3,
  json_c,
  libGL,
  libayatana-appindicator,
  libdrm,
  libgbm,
  libnotify,
  libpng,
  libpulseaudio,
  libsecret,
  libx11,
  libxcb,
  libxcomposite,
  libxcursor,
  libxdamage,
  libxext,
  libxfixes,
  libxkbcommon,
  libxrandr,
  libxscrnsaver,
  libxtst,
  makeDesktopItem,
  makeShellWrapper,
  mesa,
  nspr,
  nss,
  pango,
  patchelfUnstable,
  pipewire,
  ripgrep,
  sqlite-vec,
  systemdLibs,
  wayland,
  wrapGAppsHook3,
  xdg-utils,
  version ? "0.1.159-beta",
  hash ? "sha256-vWEXnVTIwZxva5tIeXnwHXHyi8oDfHX92umL6ipOen8=",
}:

let
  # Beta releases use a `-beta` tag suffix (e.g. `v0.1.159-beta`), while their
  # `.deb` asset filename and bundled build metadata use the bare version.
  debVersion = builtins.head (lib.splitString "-" version);
in
stdenv.mkDerivation {
  pname = "cindy";
  inherit version;

  src = fetchurl {
    url = "https://github.com/makecindy/cindy/releases/download/v${version}/cindy-${debVersion}-linux-x64-global.deb";
    inherit hash;
  };

  __structuredAttrs = true;
  strictDeps = true;

  nativeBuildInputs = [
    autoPatchelfHook
    copyDesktopItems
    dpkg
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
    json_c
    libdrm
    libgbm
    libpng
    libx11
    libxcb
    libxcomposite
    libxcursor
    libxdamage
    libxext
    libxfixes
    libxkbcommon
    libxrandr
    libxscrnsaver
    libxtst
    mesa
    nspr
    nss
    pango
    stdenv.cc.cc.lib
    systemdLibs
    wayland
  ];

  # Loaded with dlopen() by Electron or tray/notification/keyring/Wayland helpers.
  runtimeDependencies = map lib.getLib [
    libGL
    libayatana-appindicator
    libnotify
    libpulseaudio
    libsecret
    libxcursor
    pipewire
    wayland
  ];

  # Bundled ANGLE / Vulkan libraries dlopen() system GL and Wayland libraries.
  appendRunpaths = [
    "${lib.getLib libGL}/lib"
    "${lib.getLib wayland}/lib"
  ];

  # Prebuilt Electron and native Node addons should not be stripped.
  dontStrip = true;

  # The wrapper is created in postFixup to add Wayland flags and runtime PATH tools.
  dontWrapGApps = true;

  desktopItems = [
    (makeDesktopItem {
      name = "cindy";
      desktopName = "Cindy";
      genericName = "AI Assistant";
      comment = "Open-source AI agent desktop client";
      exec = "cindy %U";
      icon = "cindy";
      categories = [ "Development" ];
      mimeTypes = [
        "x-scheme-handler/cindy"
        "x-scheme-handler/xdt-maker"
      ];
      startupNotify = true;
      startupWMClass = "Cindy";
    })
  ];

  unpackPhase = ''
    runHook preUnpack
    dpkg-deb --fsys-tarfile "$src" | tar -x
    runHook postUnpack
  '';

  installPhase = ''
    runHook preInstall

    mkdir -p "$out/lib/cindy"
    cp -r usr/lib/cindy/. "$out/lib/cindy/"

    # Upstream's bundled static-pie ripgrep is corrupted by patchelf into a
    # startup segfault; swap in nixpkgs' ripgrep and sqlite-vec instead, and
    # drop the unused better-sqlite3 test addon.
    ln -sf "${ripgrep}/bin/rg" "$out/lib/cindy/resources/tools/ripgrep/rg"
    ln -sf "${sqlite-vec}/lib/vec0.so" "$out/lib/cindy/resources/app.asar.unpacked/native/sqlite-vec/linux-x64/vec0.so"
    rm -f "$out/lib/cindy/resources/app.asar.unpacked/node_modules/better-sqlite3/build/Release/test_extension.node"

    install -Dm644 usr/share/pixmaps/cindy.png "$out/share/icons/hicolor/512x512/apps/cindy.png"

    runHook postInstall
  '';

  # patchelf 0.15.2 corrupts the ~211MB Electron PIE binary (SEGV_ACCERR on
  # startup); putting patchelfUnstable (0.19.x) first on PATH covers both
  # shrink-rpath and autoPatchelfHook.
  preFixup = ''
    export PATH="${patchelfUnstable}/bin:$PATH"
  '';

  # 1. Chromium's os_crypt falls back to basic_text on unrecognized Wayland
  #    desktops (such as Umbriel), and Cindy's own workaround only covers
  #    hyprland/labwc, causing login to fail with CREDENTIAL_STORE_UNAVAILABLE.
  #    Passing --password-store=gnome-libsecret before "$@" selects Secret
  #    Service (gnome-keyring) while still allowing caller overrides.
  # 2. Umbriel ignores xdg_toplevel.set_minimized on tiled windows, which leaves
  #    Electron's Ozone Wayland window frozen/unresponsive when win.minimize()
  #    is called (same root cause as makecindy/cindy#6091). Cindy's built-in
  #    hide-to-tray workaround only checks XDG_CURRENT_DESKTOP for "hyprland"
  #    (while Hyprland-specific remote-desktop helpers check
  #    HYPRLAND_INSTANCE_SIGNATURE), so appending ":hyprland" on Umbriel routes
  #    minimize cleanly through linuxTray + win.hide().
  postFixup = ''
    makeShellWrapper "$out/lib/cindy/Cindy" "$out/bin/cindy" \
      "''${gappsWrapperArgs[@]}" \
      --suffix XDG_DATA_DIRS : "${adwaita-icon-theme}/share" \
      --suffix PATH : "${
        lib.makeBinPath [
          git
          xdg-utils
        ]
      }" \
      --run 'if [ -n "''${XDG_CURRENT_DESKTOP:-}" ]; then case ":''${XDG_CURRENT_DESKTOP,,}:" in *:umbriel:*) case ":''${XDG_CURRENT_DESKTOP,,}:" in *:hyprland:*) ;; *) export XDG_CURRENT_DESKTOP="''${XDG_CURRENT_DESKTOP}:hyprland" ;; esac ;; esac; fi' \
      --add-flags "--password-store=gnome-libsecret" \
      --add-flags "\''${NIXOS_OZONE_WL:+\''${WAYLAND_DISPLAY:+--ozone-platform-hint=auto --enable-features=WaylandWindowDecorations}}"
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck

    bundled="$(sed -n '2p' "$out/lib/cindy/resources/linux-build-info")"
    if [ "$bundled" != "${debVersion}" ]; then
      echo "the release is $bundled, not ${debVersion}" >&2
      exit 1
    fi

    # Verify bundled tool symlinks resolve and ripgrep runs cleanly.
    "$out/lib/cindy/resources/tools/ripgrep/rg" --version
    test -r "$out/lib/cindy/resources/app.asar.unpacked/native/sqlite-vec/linux-x64/vec0.so"

    # Verify the main Electron binary starts up past the dynamic loader instead
    # of segfaulting from a broken patchelf rewrite.
    export HOME="$TMPDIR/home"
    mkdir -p "$HOME"
    set +e
    out="$(DISPLAY= WAYLAND_DISPLAY= "$out/bin/cindy" --no-sandbox --version 2>&1)"
    rc=$?
    set -e
    if [ "$rc" -eq 139 ]; then
      echo "cindy segfaulted on startup (exit 139): $out" >&2
      exit 1
    fi

    runHook postInstallCheck
  '';

  # Follow the latest release, including daily `-beta` prereleases.
  # --use-github-releases avoids orphan `-beta` git tags left in releases.atom
  # after a beta is promoted to stable (whose asset URLs 404), and
  # --github-releases-limit=100 avoids paging back to the historical asset-less
  # v1.0.0 source snapshot.
  passthru.bump = [
    "--version=unstable"
    "--use-github-releases"
    "--github-releases-limit=100"
    "--build"
  ];

  meta = {
    description = "Open-source AI agent desktop client that works out of the box";
    homepage = "https://cindy.app";
    changelog = "https://github.com/makecindy/cindy/releases/tag/v${version}";
    license = lib.licenses.asl20;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
    platforms = [ "x86_64-linux" ];
    mainProgram = "cindy";
  };
}

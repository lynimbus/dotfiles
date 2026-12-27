{
  lib,
  stdenv,
  appimageTools,
  electron,
  fetchurl,
  libuv,
  patchelf,
  version ? "0.22.5-nightly.20261225.1",
  hash ? "sha256-bFYGmSm4+2o0SUycot+JCwStMrw8DITBMGmskOycHuM=",
}:

let
  pname = "paseo";

  src = fetchurl {
    url = "https://github.com/getpaseo/paseo/releases/download/v${version}/Paseo-x86_64.AppImage";
    inherit hash;
  };

  appimageContents = appimageTools.extract { inherit pname version src; };
  rpath = lib.makeLibraryPath [
    stdenv.cc.cc.lib
    libuv
  ];
  base = appimageTools.wrapType2 {
    inherit pname version src;

    extraInstallCommands = ''
      mv $out/bin/${pname} $out/bin/paseo-desktop

      mkdir -p $out/share/paseo
      cp -r ${appimageContents}/resources $out/share/paseo/resources
      chmod -R u+w $out/share/paseo/resources
      find $out/share/paseo/resources -name '*.node' -exec \
        ${patchelf}/bin/patchelf --add-rpath ${rpath} {} +

      cat > $out/bin/paseo <<EOF
      #!/bin/sh
      exec env ELECTRON_RUN_AS_NODE=1 PASEO_NODE_ENV=production PASEO_CLI="$out/bin/paseo" \
        ${lib.getExe electron} --disable-warning=DEP0040 \
        "$out/share/paseo/resources/app.asar.unpacked/dist/daemon/node-entrypoint-runner.js" \
        node-script "$out/share/paseo/resources/app.asar/node_modules/@getpaseo/cli/dist/index.js" "\$@"
      EOF

      cat > $out/bin/paseo-server <<EOF
      #!/bin/sh
      exec env ELECTRON_RUN_AS_NODE=1 PASEO_NODE_ENV=production PASEO_CLI="$out/bin/paseo" \
        ${lib.getExe electron} --disable-warning=DEP0040 \
        "$out/share/paseo/resources/app.asar.unpacked/dist/daemon/node-entrypoint-runner.js" \
        node-script "$out/share/paseo/resources/app.asar/node_modules/@getpaseo/server/dist/scripts/supervisor-entrypoint.js" "\$@"
      EOF

      chmod +x $out/bin/paseo $out/bin/paseo-server

      install -m 444 -D ${appimageContents}/Paseo.desktop $out/share/applications/paseo-desktop.desktop
      cp -r ${appimageContents}/usr/share/icons $out/share/
      substituteInPlace $out/share/applications/paseo-desktop.desktop \
        --replace-quiet 'Exec=AppRun' "Exec=$out/bin/paseo-desktop"
    '';

    passthru.bump = [
      "--use-github-releases"
      "--version=unstable"
      "--build"
    ];

    meta = {
      description = "Self-hosted daemon and desktop app for AI coding agents";
      homepage = "https://github.com/getpaseo/paseo";
      changelog = "https://github.com/getpaseo/paseo/releases/tag/v${version}";
      downloadPage = "https://github.com/getpaseo/paseo/releases";
      license = lib.licenses.asl20;
      platforms = [ "x86_64-linux" ];
      mainProgram = pname;
    };
  };
in
base.overrideAttrs (
  old:
  {
    doInstallCheck = true;
    installCheckPhase = ''
      runHook preInstallCheck

      test -x "$out/bin/paseo"
      test -x "$out/bin/paseo-server"
      test -x "$out/bin/paseo-desktop"
      test -s "$out/share/paseo/resources/app.asar"
      test -s "$out/share/paseo/resources/app.asar.unpacked/dist/daemon/node-entrypoint-runner.js"
      test -s "$out/share/applications/paseo-desktop.desktop"
      sh -n "$out/bin/paseo"
      sh -n "$out/bin/paseo-server"

      runHook postInstallCheck
    '';
  }
  // lib.optionalAttrs (old ? buildCommand) {
    buildCommand = ''
      ${old.buildCommand}
      if [ -n "''${doInstallCheck:-}" ]; then
        runPhase installCheckPhase
      fi
    '';
  }
)

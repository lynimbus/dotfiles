{
  lib,
  appimageTools,
  fetchurl,
}:

let
  pname = "browseros-neo";
  version = "0.52.1.1";
  releaseTag = "browserclaw/v0.52.0";

  src = fetchurl {
    url = "https://github.com/browseros-ai/BrowserOS/releases/download/${releaseTag}/BrowserOS_neo_v${version}_x64.AppImage";
    hash = "sha256-xiwFDB/Wdih7EbIDKUqwXI7mrYrvojaarb2gs34aE3k=";
  };

  appimageContents = appimageTools.extract { inherit pname version src; };
in
appimageTools.wrapType2 {
  inherit pname version src;

  extraInstallCommands = ''
    install -m 444 -D ${appimageContents}/browserclaw.desktop -t $out/share/applications
    cp -r ${appimageContents}/usr/share/icons $out/share/
    substituteInPlace $out/share/applications/browserclaw.desktop \
      --replace-quiet 'Exec=AppRun' "Exec=$out/bin/${pname}"
  '';

  # Upstream publishes the asset under a release tag (`browserclaw/v0.52.0`)
  # that differs from the app version (`0.52.1.1`), so nix-update cannot track it.
  passthru.bump = null;

  meta = {
    description = "AI agent-ready Chromium browser for parallel human and agent workflows";
    homepage = "https://www.browseros.com/";
    downloadPage = "https://github.com/browseros-ai/BrowserOS/releases";
    license = lib.licenses.agpl3Only;
    platforms = [ "x86_64-linux" ];
    mainProgram = pname;
  };
}

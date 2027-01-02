{
  lib,
  appimageTools,
  callPackage,
}:

let
  pname = "browseros-neo";
  source = (callPackage ./_sources/generated.nix { }).browseros-neo;
  # nvfetcher encodes "<releaseTag>/<assetFilename>" as version because the
  # browserclaw/* tag can differ from the BrowserOS_neo_v*_x64.AppImage version.
  versionMatch = builtins.match ".*/BrowserOS_neo_v([^_]+)_x64\\.AppImage$" source.version;
  version =
    if versionMatch != null then
      builtins.head versionMatch
    else
      throw "browseros-neo: unexpected nvfetcher version '${source.version}'";
  inherit (source) src;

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

  # Managed by nvfetcher (pkgs/nvfetcher.toml), not nix-update.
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

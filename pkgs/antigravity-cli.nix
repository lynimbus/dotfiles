{
  lib,
  stdenvNoCC,
  callPackage,
  autoPatchelfHook,
  versionCheckHook,
  # Source and version are managed by nvfetcher (pkgs/nvfetcher.toml ->
  # pkgs/_sources/generated.nix). nixpkgs carries this package too, but its
  # version trails upstream's latest release, and overlay.nix replaces the
  # nixpkgs attribute in place.
}:

let
  source = (callPackage ./_sources/generated.nix { }).antigravity-cli;
  inherit (source) version src;
in
stdenvNoCC.mkDerivation {
  pname = "antigravity-cli";
  inherit version src;

  # Upstream publishes a single dynamically linked glibc ELF per platform, so
  # patchelf is needed to point it at the store. The archive holds one file
  # named antigravity, which upstream's install.sh puts on PATH as agy.
  sourceRoot = ".";

  nativeBuildInputs = [ autoPatchelfHook ];

  dontConfigure = true;
  dontBuild = true;

  installPhase = ''
    runHook preInstall
    install -Dm755 antigravity $out/bin/agy
    runHook postInstall
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ versionCheckHook ];

  passthru.bump = null;

  meta = {
    description = "Google's terminal agent client for Antigravity";
    homepage = "https://antigravity.google/product/antigravity-cli";
    changelog = "https://github.com/google-antigravity/antigravity-cli/releases/tag/${version}";
    license = lib.licenses.unfree;
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
    platforms = [ "x86_64-linux" ];
    mainProgram = "agy";
  };
}

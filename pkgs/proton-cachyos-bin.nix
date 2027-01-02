{
  lib,
  stdenvNoCC,
  callPackage,
  mkProtonBinDerivation,
}:

let
  # Source and version are managed by nvfetcher (pkgs/nvfetcher.toml ->
  # pkgs/_sources/generated.nix), which queries published GitHub releases and
  # matches only cachyos-X.Y-YYYYMMDD-slr (excluding nightly and llvm builds).
  source = (callPackage ./_sources/generated.nix { }).proton-cachyos-bin;
  inherit (source) version;

  # nvfetcher fetches the raw .tar.xz via fetchurl (no eval-time download like
  # fetchTarball), and mkProtonBinDerivation expects an unpacked directory.
  src = stdenvNoCC.mkDerivation {
    name = "proton-cachyos-${version}-slr-x86_64_v3";
    src = source.src;
    dontUnpack = true;
    dontConfigure = true;
    dontBuild = true;
    dontFixup = true;
    installPhase = ''
      mkdir -p $out
      tar -xJf "$src" --strip-components=1 -C $out
    '';
  };
in
(mkProtonBinDerivation (finalAttrs: {
  steamDisplayName = "Proton-CachyOS";

  pname = "proton-cachyos-bin";
  inherit version;

  variants = {
    "x86_64-linux" = {
      toolName = "proton-cachyos-${finalAttrs.version}-slr-x86_64_v3";
      inherit src;
    };
  };

  # Managed by nvfetcher (pkgs/nvfetcher.toml), not nix-update.
  passthru.bump = null;

  meta = {
    description = ''
      Compatibility tool for Steam Play built by CachyOS (SLR x86-64-v3).

      (Intended for use in `programs.steam.extraCompatPackages` and Lutris.)
    '';
    homepage = "https://github.com/CachyOS/proton-cachyos";
    changelog = "https://github.com/CachyOS/proton-cachyos/releases/tag/cachyos-${finalAttrs.version}-slr";
    license = lib.licenses.bsd3;
  };
})).overrideAttrs
  {
    doInstallCheck = true;
    installCheckPhase = ''
      runHook preInstallCheck
      test -f "$steamcompattool/compatibilitytool.vdf"
      test -x "$steamcompattool/proton"
      runHook postInstallCheck
    '';
  }

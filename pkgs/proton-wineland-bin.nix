{
  lib,
  stdenvNoCC,
  callPackage,
  mkProtonBinDerivation,
}:

let
  # Source and version are managed by nvfetcher (pkgs/nvfetcher.toml ->
  # pkgs/_sources/generated.nix), which queries published GitHub releases and
  # matches only wineland-X.Y-YYYYMMDD (excluding -hf* hotfix tags).
  source = (callPackage ./_sources/generated.nix { }).proton-wineland-bin;
  inherit (source) version;

  # nvfetcher fetches the raw .tar.xz via fetchurl (no eval-time download like
  # fetchTarball), and mkProtonBinDerivation expects an unpacked directory.
  src = stdenvNoCC.mkDerivation {
    name = "proton-wineland-${version}-x86_64_v3";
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
  steamDisplayName = "Proton-Wineland";

  pname = "proton-wineland-bin";
  inherit version;

  variants = {
    "x86_64-linux" = {
      toolName = "proton-wineland-${finalAttrs.version}-x86_64_v3";
      inherit src;
    };
  };

  # Managed by nvfetcher (pkgs/nvfetcher.toml), not nix-update.
  passthru.bump = null;

  meta = {
    description = ''
      Compatibility tool for Steam Play based on Proton-CachyOS with Wayland-first defaults.

      (Intended for use in `programs.steam.extraCompatPackages` and Lutris.)
    '';
    homepage = "https://github.com/nanomatters/proton-salkim";
    changelog = "https://github.com/nanomatters/proton-salkim/releases/tag/wineland-${finalAttrs.version}";
    license = lib.licenses.bsd3;
  };
})).overrideAttrs
  {
    doInstallCheck = true;
    installCheckPhase = ''
      runHook preInstallCheck
      test -f "$steamcompattool/compatibilitytool.vdf"
      runHook postInstallCheck
    '';
  }

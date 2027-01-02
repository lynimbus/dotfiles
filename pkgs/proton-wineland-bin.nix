{
  lib,
  mkProtonBinDerivation,
  fetchzip,
  version ? "11.0-20261231",
  hash ? "sha256-eX9hzDexfWy0yv7sydXKia6k+KNEGnc5JgBh3+Pmy8M=",
}:

let
  src = fetchzip {
    url = "https://github.com/nanomatters/proton-salkim/releases/download/wineland-${version}/proton-wineland-${version}-x86_64_v3.tar.xz";
    inherit hash;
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

  # Upstream pushes an annotated tag before CI uploads tarballs to a draft
  # release, so releases.atom advertises unpublished tags whose asset URLs 404.
  # --use-github-releases queries the Releases API, which only lists published
  # releases. Restrict the regex to X.Y-YYYYMMDD because nix-update splits on
  # the last '-', so a -hf1 hotfix tag (e.g. 11.0-20261211-hf1) compares newer
  # than every later dated release and shadows future updates.
  passthru.bump = [
    "--use-github-releases"
    "--version-regex=^wineland-(\\d+\\.\\d+-\\d+)$"
    "--build"
  ];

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
    # mkProtonBinDerivation sets `src` via `inherit (variants.${system}) src`,
    # which puts `unsafeGetAttrPos "src"` inside nixpkgs instead of this file
    # and breaks nix-update. Re-declaring `src` here restores its position.
    inherit src;
    doInstallCheck = true;
    installCheckPhase = ''
      runHook preInstallCheck
      test -f "$steamcompattool/compatibilitytool.vdf"
      runHook postInstallCheck
    '';
  }

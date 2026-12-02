{
  lib,
  buildMyGoApp,
  fetchFromGitHub,
  fetchurl,
  # The release archive supplies icons, mayoi.desktop, and libghostty-vt.so.
  # `just bump mayoi` (nix-update --custom-dep tarball) moves all hashes together.
  version ? "0.23.11",
  hash ? "sha256-I6olBsofiTP8POYRtYoTWFY86qOaUf0iJC35AGC7csg=",
  archiveSuffix ? "linux-amd64",
  archiveHash ? "sha256-30UqjWyvoWYparDcDyk80NE7VQ078d/j7yCTUdx0Zj4=",
  vendorHash ? "sha256-1TSPBpDIlqC7hfPy4Qt79q03sex5w/3x3oLcgb5I5O8=",
}:

let
  tarball = fetchurl {
    url = "https://github.com/sorrycc/Mayoi/releases/download/v${version}/mayoi-${version}-${archiveSuffix}.tar.gz";
    hash = archiveHash;
  };

  src = fetchFromGitHub {
    owner = "sorrycc";
    repo = "Mayoi";
    tag = "v${version}";
    inherit hash;
  };
in
buildMyGoApp {
  pname = "mayoi";
  inherit
    version
    src
    vendorHash
    tarball
    ;
  subPackages = [ "./cmd/mayoi" ];
  packageName = "Mayoi";
  packageIdentifier = "dev.mayoi.editor";
  tarballResources = [
    "icon.png"
    "mayoi.png"
    "libghostty-vt.so"
  ];

  # Tests open windows and load libghostty-vt.so; displaySmokeCheck covers the binary.
  doCheck = false;
  displaySmokeCheck = true;

  meta = {
    description = "Code editor that draws its own UI on the GPU, with tabs, splits, plugins and a Vim mode";
    homepage = "https://github.com/sorrycc/Mayoi";
    changelog = "https://github.com/sorrycc/Mayoi/releases/tag/v${version}";
    license = lib.licenses.mit;
    mainProgram = "mayoi";
    platforms = [ "x86_64-linux" ];
    sourceProvenance = [
      lib.sourceTypes.fromSource
      lib.sourceTypes.binaryNativeCode
    ];
  };
}

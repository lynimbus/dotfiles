{
  lib,
  stdenv,
  fetchFromGitHub,
  makeWrapper,
  bash,
  coreutils,
  findutils,
  gawk,
  gnugrep,
  gnused,
  perl,
  procps,
  util-linux,
  # Upstream has no release tags; bump version, rev, and hash manually (no passthru.bump).
  version ? "0-unstable-2026-11-11",
  rev ? "49e27ed949384b69b07c1bb52c43ce5cd3e145ba",
  hash ? "sha256-qCO0WuL3P3dT02nxe0nuLe5xpgwLO2sssBcfNnlI07M=",
}:

stdenv.mkDerivation {
  pname = "blackhole";
  inherit version;

  src = fetchFromGitHub {
    owner = "tommy0103";
    repo = "blackhole";
    inherit rev hash;
  };

  nativeBuildInputs = [ makeWrapper ];

  dontBuild = true;
  dontConfigure = true;
  # Only bin/blackhole runs on the host; other scripts are copied into a Debian image and must keep their shebangs.
  dontPatchShebangs = true;

  installPhase = ''
    runHook preInstall

    root=$out/share/blackhole
    mkdir -p "$root" "$out/bin"
    cp -r . "$root"

    patchShebangs --host "$root/bin/blackhole"

    makeWrapper "$root/bin/blackhole" "$out/bin/blackhole" \
      --prefix PATH : ${
        lib.makeBinPath [
          bash
          coreutils
          findutils
          gawk
          gnugrep
          gnused
          perl
          procps
          util-linux
        ]
      }

    # Expose the claude alias that upstream's install subcommand would create.
    ln -s blackhole "$out/bin/claude"

    runHook postInstall
  '';

  meta = {
    description = "Run Claude Code in a Linux container with only the current project mounted";
    homepage = "https://github.com/tommy0103/blackhole";
    license = lib.licenses.mit;
    mainProgram = "blackhole";
    platforms = lib.platforms.linux;
  };
}

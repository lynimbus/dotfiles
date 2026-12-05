{ pkgs, username, ... }:

let
  # nixpkgs's obs-studio runs addDriverRunpath on lib/*.so and
  # lib/obs-modules/core/*.so, but skips bin/.obs-nvenc-test-wrapped unless
  # cudaSupport = true (which rebuilds OBS from source and loses binary cache
  # hits). Without /run/opengl-driver/lib on its lookup path, obs-nvenc-test
  # fails to dlopen libnvidia-encode.so.1 and obs-nvenc.so refuses to load.
  # Wrap the upstream binaries with the driver directory instead so NVENC
  # (H.264 / HEVC / AV1) works out of the box without recompiling OBS.
  driverLib = "${pkgs.addDriverRunpath.driverLink}/lib";

  obsStudioPkg = pkgs.symlinkJoin {
    inherit (pkgs.obs-studio) pname version meta;
    paths = [ pkgs.obs-studio ];
    nativeBuildInputs = [ pkgs.makeWrapper ];
    postBuild = ''
      rm -f $out/bin/obs $out/bin/obs-nvenc-test
      makeWrapper ${pkgs.obs-studio}/bin/obs $out/bin/obs \
        --suffix LD_LIBRARY_PATH : "${driverLib}"
      makeWrapper ${pkgs.obs-studio}/bin/obs-nvenc-test $out/bin/obs-nvenc-test \
        --suffix LD_LIBRARY_PATH : "${driverLib}"
    '';
  };
in
{
  home-manager.users.${username} = {
    home.packages = [ obsStudioPkg ];
  };
}

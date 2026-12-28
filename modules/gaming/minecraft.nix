{ pkgs, username, ... }:

let
  # Upstream FreesmLauncher wrapper (from github:FreesmTeam/FreesmLauncher/develop)
  # bundles OpenJDK 8/17/21/25 via FREESMLAUNCHER_JAVA_PATHS (covering legacy MC
  # through MC 26.1+ / 26.2 / 26.3), gamemode, controller/TTS support, and sets
  # LD_LIBRARY_PATH with addDriverRunpath, vulkan-loader, glfw3-minecraft,
  # openal (PipeWire + PulseAudio + ALSA), and X11 libraries.
  # Wrap only the entrypoint with symlinkJoin so launched games default to the
  # RTX 4060 via PRIME render offload (keeping the launcher open keeps the dGPU
  # awake; override env vars to force iGPU).
  freesmlauncherPkg = pkgs.symlinkJoin {
    inherit (pkgs.freesmlauncher) pname version meta;
    paths = [ pkgs.freesmlauncher ];
    nativeBuildInputs = [ pkgs.makeWrapper ];
    postBuild = ''
      rm -f $out/bin/freesmlauncher
      makeWrapper ${pkgs.freesmlauncher}/bin/freesmlauncher $out/bin/freesmlauncher \
        --set-default __NV_PRIME_RENDER_OFFLOAD "1" \
        --set-default __NV_PRIME_RENDER_OFFLOAD_PROVIDER "NVIDIA-G0" \
        --set-default __GLX_VENDOR_LIBRARY_NAME "nvidia" \
        --set-default __VK_LAYER_NV_optimus "NVIDIA_only"
    '';
  };
in
{
  home-manager.users.${username} = {
    home.packages = [
      freesmlauncherPkg
    ];
  };
}

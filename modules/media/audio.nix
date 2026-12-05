{ pkgs, username, ... }:

{
  services.pulseaudio.enable = false;
  security.rtkit.enable = true;
  services.pipewire = {
    enable = true;
    alsa.enable = true;
    alsa.support32Bit = true;
    pulse.enable = true;
  };

  home-manager.users.${username} = {
    xdg.configFile."pipewire/pipewire.conf.d/99-rnnoise.conf".text = ''
      context.modules = [
        {
          name = libpipewire-module-filter-chain
          args = {
            node.description = "Auto Gain + Noise Cancel Source"
            media.name = "Auto Gain + Noise Cancel Source"

            filter.graph = {
              nodes = [
                {
                  type = ladspa
                  name = gain_control
                  plugin = "${pkgs.ladspaPlugins}/lib/ladspa/dyson_compress_1403.so"
                  label = dysonCompress
                  control = {
                    "Peak limit (dB)" = -6.0
                    "Release time (s)" = 0.2
                    "Fast compression ratio" = 0.6
                    "Compression ratio" = 0.6
                  }
                }
                {
                  type = ladspa
                  name = rnnoise
                  plugin = "${pkgs.rnnoise-plugin}/lib/ladspa/librnnoise_ladspa.so"
                  label = noise_suppressor_mono
                  control = {
                    "VAD Threshold (%)" = 80.0
                    "VAD Grace Period (ms)" = 200
                    "Retroactive VAD Grace (ms)" = 0
                  }
                }
              ]
            }

            capture.props = {
              node.name = capture.rnnoise_source
              node.passive = true
              audio.rate = 48000
            }

            playback.props = {
              node.name = rnnoise_source
              media.class = Audio/Source
              audio.rate = 48000
            }
          }
        }
      ]
    '';
  };
}

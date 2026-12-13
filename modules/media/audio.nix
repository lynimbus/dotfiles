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
                  name = rnnoise
                  plugin = "${pkgs.rnnoise-plugin}/lib/ladspa/librnnoise_ladspa.so"
                  label = noise_suppressor_mono
                  control = {
                    "VAD Threshold (%)" = 50.0
                    "VAD Grace Period (ms)" = 200
                    "Retroactive VAD Grace (ms)" = 0
                  }
                }
                {
                  type = ladspa
                  name = mic_gain
                  plugin = "${pkgs.ladspaPlugins}/lib/ladspa/amp_1181.so"
                  label = amp
                  control = {
                    "Amps gain (dB)" = 10.0
                  }
                }
                {
                  type = ladspa
                  name = gain_control
                  plugin = "${pkgs.ladspaPlugins}/lib/ladspa/dyson_compress_1403.so"
                  label = dysonCompress
                  control = {
                    "Peak limit (dB)" = -3.0
                    "Release time (s)" = 0.4
                    "Fast compression ratio" = 0.4
                    "Compression ratio" = 0.4
                  }
                }
              ]
              links = [
                { output = "rnnoise:Output" input = "mic_gain:Input" }
                { output = "mic_gain:Output" input = "gain_control:Input" }
              ]
              inputs = [ "rnnoise:Input" ]
              outputs = [ "gain_control:Output" ]
            }

            audio.rate = 48000
            audio.channels = 1
            audio.position = [ MONO ]

            capture.props = {
              node.name = capture.rnnoise_source
              node.passive = true
            }

            playback.props = {
              node.name = rnnoise_source
              media.class = Audio/Source
            }
          }
        }
      ]
    '';
  };
}

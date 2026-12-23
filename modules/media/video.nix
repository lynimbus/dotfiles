{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    # CLI mpv config; Haruna manages its own libmpv settings in harunarc.
    programs.mpv = {
      enable = true;

      config = {
        # Use gpu-next for HDR/Vulkan and auto-safe to fall back to software decoding when needed.
        vo = "gpu-next";
        hwdec = "auto-safe";
        profile = "gpu-hq";

        save-position-on-quit = true;

        sub-auto = "fuzzy";
        audio-file-auto = "fuzzy";
        alang = "zh,chi,ja,en";
        slang = "zh,chi,en";
      };

      # Vim-style seeking; ab-loop moves from l to a.
      bindings = {
        h = "seek -5";
        l = "seek 5";
        H = "seek -60";
        a = "ab-loop";
      };
    };

    # yt-dlp is required on PATH by mpv's and Haruna's ytdl_hook for streaming URLs.
    home.packages = with pkgs; [
      haruna
      yt-dlp
    ];
  };
}

{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = with pkgs; [
      mygo-music
      ffmpeg
      imagemagick
      poppler
    ];
  };
}

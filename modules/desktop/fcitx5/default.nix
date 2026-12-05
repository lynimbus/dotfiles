{ pkgs, username, ... }:

{
  i18n.inputMethod = {
    enable = true;
    type = "fcitx5";
    fcitx5 = {
      waylandFrontend = true;
      addons = with pkgs; [
        (fcitx5-rime.override {
          rimeDataPkgs = [ rime-ice ];
        })
        fcitx5-hymt-translate
      ];
    };
  };

  home-manager.users.${username} =
    { liveFiles, ... }:
    {
      xdg.dataFile = liveFiles {
        from = "desktop/fcitx5/rime";
        into = "fcitx5/rime";
        files = [
          "default.custom.yaml"
        ];
      };
    };
}

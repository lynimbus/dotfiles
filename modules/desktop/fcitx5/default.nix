{ pkgs, username, ... }:

{
  i18n.inputMethod = {
    enable = true;
    type = "fcitx5";
    fcitx5 = {
      waylandFrontend = true;
      addons = with pkgs; [
        (fcitx5-rime.override {
          rimeDataPkgs = [
            rime-ice
            # qwen14b-zh-hans.gram + 校准扩展词库，供 modules/desktop/fcitx5/rime/
            # 下的挂载表与 rime_ice.custom.yaml 使用。
            rime-qwen-freq
          ];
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
          "rime_ice.custom.yaml"
          "rime_ice_qwen.dict.yaml"
          "melt_eng_qwen.dict.yaml"
          "melt_eng.custom.yaml"
        ];
      };
    };
}

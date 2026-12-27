{
  lib,
  pkgs,
  username,
  ...
}:

let
  # Shared fontconfig defaults and CJK alias rules used by both NixOS system
  # fontconfig and Home Manager's per-user fontconfig (which Steam's Pressure
  # Vessel sandbox reads via 50-user.conf while shadowing /etc/fonts).
  defaultFonts = {
    sansSerif = [
      "Inter"
      "Noto Sans"
      "Noto Sans CJK SC"
      "Noto Sans CJK TC"
      "Noto Sans CJK JP"
      "DejaVu Sans"
    ];
    serif = [
      "Noto Serif"
      "Noto Serif CJK SC"
      "Noto Serif CJK TC"
      "Noto Serif CJK JP"
      "DejaVu Serif"
    ];
    monospace = [
      "JetBrains Mono"
      "DejaVu Sans Mono"
      "Noto Sans Mono"
      "Noto Sans Mono CJK SC"
      "Noto Sans Mono CJK TC"
      "Noto Sans Mono CJK JP"
    ];
    emoji = [ "Noto Color Emoji" ];
  };

  genericMatch = from: to: ''
    <match target="pattern">
      <test qual="any" name="family"><string>${from}</string></test>
      <edit name="family" mode="assign" binding="same"><string>${to}</string></edit>
    </match>
  '';

  preferAliases =
    target: families:
    lib.concatMapStrings (family: ''
      <alias>
        <family>${family}</family>
        <prefer><family>${target}</family></prefer>
      </alias>
    '') families;

  cjkAliasesXml = ''
    <?xml version="1.0"?>
    <!DOCTYPE fontconfig SYSTEM "urn:fontconfig:fonts.dtd">
    <fontconfig>
    ${genericMatch "system-ui" "sans-serif"}
    ${genericMatch "ui-sans-serif" "sans-serif"}
    ${genericMatch "ui-serif" "serif"}
    ${genericMatch "ui-monospace" "monospace"}
    <alias>
      <family>Motiva Sans</family>
      <default><family>sans-serif</family></default>
    </alias>
    ${preferAliases "Noto Sans CJK SC" [
      "Microsoft YaHei"
      "Microsoft YaHei UI"
      "PingFang SC"
      "Hiragino Sans GB"
      "SimHei"
      "WenQuanYi Zen Hei"
      "WenQuanYi Micro Hei"
      "Noto Sans SC"
    ]}
    ${preferAliases "Noto Sans CJK TC" [
      "PingFang TC"
      "Microsoft JhengHei"
    ]}
    ${preferAliases "Noto Serif CJK SC" [
      "SimSun"
      "NSimSun"
      "Songti SC"
    ]}
    </fontconfig>
  '';
in
{
  # Disable NixOS's default font set because it pulls in the CFF2 variable
  # noto-fonts-cjk-* (.otf.ttc) and unifont; older FreeType/Skia/CEF runtimes
  # (such as Steam's Pressure Vessel) can skip variable CFF2 TTC faces and fall
  # back to Maple Mono NF CN (1.2em wide CJK).
  fonts.enableDefaultPackages = false;

  fonts.packages = with pkgs; [
    dejavu_fonts
    liberation_ttf
    gyre-fonts
    freefont_ttf
    noto-fonts
    noto-fonts-cjk-sans-static
    noto-fonts-cjk-serif-static
    noto-fonts-color-emoji
    inter
    rubik
    jetbrains-mono
    nerd-fonts.jetbrains-mono
    maple-mono."NF-CN"
    fira-code
    intel-one-mono
    nerd-fonts.intone-mono
  ];

  fonts.fontconfig = {
    inherit defaultFonts;
    localConf = cjkAliasesXml;
  };

  home-manager.users.${username} = {
    # Steam's Pressure Vessel container shadows /etc/fonts and only reads
    # per-user fontconfig under ~/.config/fontconfig/conf.d.
    fonts.fontconfig = {
      inherit defaultFonts;
      configFile."cjk-aliases" = {
        enable = true;
        priority = 53;
        text = cjkAliasesXml;
      };
    };
  };
}

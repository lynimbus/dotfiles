# The data behind the overview desktop app: what this flake installs and how it
# is configured, read out of the evaluated configuration rather than restated by
# hand. The app evaluates this file directly on launch and on Refresh.
#
# Packages are classified automatically into the same scenario folders under
# modules/<scenario>/ that declare them (using NixOS/Home Manager module
# definition locations), so adding or moving a module reaches the page on the
# next refresh without maintaining a manual list here.
let
  flake = builtins.getFlake (toString ../..);
  repoSrc = toString flake;
  hostName = builtins.head (builtins.attrNames flake.nixosConfigurations);
  nixos = flake.nixosConfigurations.${hostName};
  system = nixos.pkgs.stdenv.hostPlatform.system;
  pkgs = flake.legacyPackages.${system};
  systemConfig = nixos.config;
  userName = builtins.head (builtins.attrNames systemConfig.home-manager.users);
  home = systemConfig.home-manager.users.${userName};
  hmOpts = nixos.options.home-manager.users.valueMeta.attrs.${userName}.configuration.options;

  hasPrefix =
    prefix: str:
    builtins.stringLength str >= builtins.stringLength prefix
    && builtins.substring 0 (builtins.stringLength prefix) str == prefix;

  stripPrefix =
    prefix: str:
    if hasPrefix prefix str then
      builtins.substring (builtins.stringLength prefix) (
        builtins.stringLength str - builtins.stringLength prefix
      ) str
    else
      str;

  # Extract scenario name and repo-relative module path from a module file path
  # inside this flake's modules/<scenario>/ tree.
  modulesPrefix = repoSrc + "/modules/";

  originOf =
    file:
    if hasPrefix modulesPrefix file then
      let
        rel = stripPrefix modulesPrefix file;
        m = builtins.match "([^/]+)(/.*)?" rel;
      in
      if m == null then
        null
      else
        {
          scenario = builtins.head m;
          module = "modules/" + rel;
        }
    else
      null;

  originFromEnable =
    opt:
    let
      defs = opt.definitionsWithLocations or [ ];
      origins = builtins.filter (x: x != null) (map (d: originOf d.file) defs);
    in
    if origins == [ ] then null else builtins.head origins;

  # Resolve the owning modules/<scenario>/ file for each home.packages
  # definition: either directly from our repo module, or via the HM
  # programs.<name>.enable / xdg.mimeApps.enable option that added it.
  originForDef =
    d:
    let
      direct = originOf d.file;
      progMatch = builtins.match ".*/modules/programs/([^/.]+)(\\.nix)?" d.file;
      progName = if progMatch == null then null else builtins.head progMatch;
      fromProg =
        if progName != null && hmOpts.programs ? ${progName} && hmOpts.programs.${progName} ? enable then
          originFromEnable hmOpts.programs.${progName}.enable
        else
          null;
      fromMime =
        if builtins.match ".*/modules/misc/xdg/mime\\.nix" d.file != null then
          originFromEnable hmOpts.xdg.mimeApps.enable
        else
          null;
      fromFirstPkg =
        if d.value != [ ] then
          let
            p0 = builtins.head d.value;
            n = if builtins.isAttrs p0 then p0.pname or p0.name or "" else "";
          in
          if n != "" && hmOpts.programs ? ${n} && hmOpts.programs.${n} ? enable then
            originFromEnable hmOpts.programs.${n}.enable
          else
            null
        else
          null;
    in
    if direct != null then
      direct
    else if fromProg != null then
      fromProg
    else if fromMime != null then
      fromMime
    else
      fromFirstPkg;

  originMap = builtins.listToAttrs (
    builtins.concatMap (
      d:
      let
        origin = originForDef d;
      in
      if origin == null then
        [ ]
      else
        builtins.concatMap (
          p:
          if builtins.isAttrs p then
            [
              {
                name = p.pname or p.name or "?";
                value = origin;
              }
            ]
          else
            [ ]
        ) d.value
    ) hmOpts.home.packages.definitionsWithLocations
  );

  # Local derivations are detected directly from their definition path inside
  # this flake (covering pkgs/* and inline modules/* derivations like memo or
  # hy-mt2-server), with bumpMatrix pnames as a fallback if position is absent.
  localBumpPnames = map (name: pkgs.${name}.pname or pkgs.${name}.name or name) (
    builtins.attrNames pkgs.bumpMatrix
  );

  isLocalDrv =
    drv:
    let
      pos = (drv.meta or { }).position or "";
      pname = drv.pname or drv.name or "";
    in
    (pos != "" && hasPrefix repoSrc pos) || builtins.elem pname localBumpPnames;

  # home-manager's own build-time scaffolding lands in home.packages too
  # (session variables, a manpage, empty MIME and font directories). None of it
  # is a program the user starts, so the page does not show it.
  isInternal =
    pname: builtins.match "(dummy-.*|hm-session-vars.*|home-configuration-.*)" pname != null;

  sectionOrder = [
    "desktop"
    "shell"
    "dev"
    "ai"
    "gaming"
    "media"
    "network"
    "core"
  ];

  sectionLabels = {
    desktop = "Desktop";
    shell = "Shell & CLI";
    dev = "Development";
    ai = "AI & Agents";
    gaming = "Gaming";
    media = "Media & Audio";
    network = "Network";
    core = "Core";
  };

  # The icon a desktop package ships, if it ships one. Read from the store the
  # derivation points at, so it is the same icon the launcher shows.
  iconCandidates = [
    "256x256/apps"
    "512x512/apps"
    "scalable/apps"
    "128x128/apps"
  ];

  findIcon =
    drv:
    let
      out = if drv.outPath or null == null then null else drv.outPath;
      probe =
        dir:
        let
          full = out + "/share/icons/hicolor/" + dir;
        in
        if builtins.pathExists full then
          map (name: {
            path = full + "/" + name;
            svg = builtins.match ".*\\.svg" name != null;
          }) (builtins.attrNames (builtins.readDir full))
        else
          [ ];
    in
    if out == null then
      null
    else
      let
        found = builtins.concatMap probe iconCandidates;
      in
      if found == [ ] then null else (builtins.head found).path;

  pkgInfo =
    drv:
    let
      pname = drv.pname or drv.name or "unknown";
      meta = drv.meta or { };
      origin =
        originMap.${pname} or {
          scenario = "core";
          module = null;
        };
      licences =
        if meta.license or null == null then
          [ ]
        else if builtins.isList meta.license then
          map (l: l.shortName or l.spdxId or "unknown") meta.license
        else
          [ (meta.license.shortName or meta.license.spdxId or "unknown") ];
    in
    {
      inherit pname;
      version = drv.version or null;
      description = meta.description or null;
      homepage = meta.homepage or null;
      license = licences;
      local = isLocalDrv drv;
      section = origin.scenario;
      module = origin.module;
      icon = findIcon drv;
    };

  # A package is reachable from more than one module (fish arrives with zoxide
  # and with home-manager's own list), and the page shows one card per app.
  dedupe =
    list:
    builtins.foldl' (
      acc: item: if builtins.any (seen: seen.pname == item.pname) acc then acc else acc ++ [ item ]
    ) [ ] list;

  flatten = groups: builtins.concatMap (group: group.items) groups;

  packages = builtins.filter (p: !isInternal p.pname) (dedupe (map pkgInfo home.home.packages));

  sections = builtins.filter (s: s.items != [ ]) (
    map (key: {
      id = key;
      label = sectionLabels.${key};
      items = builtins.filter (p: p.section == key) packages;
    }) sectionOrder
  );
in
{
  meta = {
    hostname = hostName;
    inherit system;
    stateVersion = systemConfig.system.stateVersion;
    nixpkgsRev = flake.inputs.nixpkgs.shortRev or "unknown";
    homeManagerRev = flake.inputs.home-manager.shortRev or "unknown";
    packageCount = builtins.length packages;
    localCount = builtins.length (builtins.filter (p: p.local) packages);
  };

  inherit sections;
  total = builtins.length (flatten sections);

  core = {
    kernel = "${systemConfig.boot.kernelPackages.kernel.pname or "linux"} ${
      systemConfig.boot.kernelPackages.kernel.version or ""
    }";
    bootloader =
      if systemConfig.boot.loader.systemd-boot.enable then
        if systemConfig.boot.loader.systemd-boot.bootCounting.enable then
          "systemd-boot (boot counting)"
        else
          "systemd-boot"
      else
        "other";
    timezone = systemConfig.time.timeZone;
    locale = systemConfig.i18n.defaultLocale;
    etcOverlay = systemConfig.system.etc.overlay.enable;
    zramSwap = systemConfig.zramSwap.enable;
    nixLd = systemConfig.programs.nix-ld.enable;
    comma = systemConfig.programs.comma.enable;
    nh = systemConfig.programs.nh.enable;
  };

  programs = {
    fish = {
      enable = home.programs.fish.enable;
      aliases = home.programs.fish.shellAliases;
      # The module's own script verbatim. A summary sentence here would be prose
      # the page cannot translate, and a summary of the truth is still a second
      # copy of it; the page trims the indentation and shows the lines.
      interactiveShellInit = home.programs.fish.interactiveShellInit;
    };
    git = {
      enable = home.programs.git.enable;
      settings = home.programs.git.settings;
    };
    jujutsu = {
      enable = home.programs.jujutsu.enable;
      settings = home.programs.jujutsu.settings;
    };
    ssh = {
      enable = home.programs.ssh.enable;
      hosts = builtins.attrNames home.programs.ssh.settings;
    };
    ghostty = {
      enable = home.programs.ghostty.enable;
      settings = home.programs.ghostty.settings;
    };
    tmux = {
      enable = home.programs.tmux.enable;
      keyMode = home.programs.tmux.keyMode;
      terminal = home.programs.tmux.terminal;
      mouse = home.programs.tmux.mouse;
    };
    zoxide = {
      enable = home.programs.zoxide.enable;
      options = home.programs.zoxide.options;
    };
    direnv = {
      enable = home.programs.direnv.enable;
      nixDirenv = home.programs.direnv.nix-direnv.enable;
    };
  };

  desktop = {
    windowManagers = [
      # mode is a token, not a phrase: the page words it in whichever language is
      # selected, so no English leaks into the data.
      {
        name = "umbriel";
        enable = home.programs.umbriel.enable;
        mode = "scrollable";
      }
    ];
    shell = "noctalia";
    greeter =
      if systemConfig.services.displayManager.noctalia-greeter.enable then "noctalia-greeter" else "";
    sessionVariables = home.home.sessionVariables;
    userServices = builtins.attrNames home.systemd.user.services;
    userTimers = builtins.attrNames home.systemd.user.timers;
    inputMethod = systemConfig.i18n.inputMethod.type;
    fonts = [
      "Noto Sans / CJK / Color Emoji"
      "JetBrainsMono Nerd Font"
      "Maple Mono NF CN"
      "Fira Code"
      "Intel One Mono"
      "Intone Mono"
    ];
  };

  ai = {
    docker = systemConfig.virtualisation.docker.enable;
    t3code = home.programs.t3code-jj.enable;
    hyMt2 = home.systemd.user.services ? hy-mt2-server;
    memoDigest = home.systemd.user.timers ? memo-digest;
  };

  network = {
    networkManager = systemConfig.networking.networkmanager.enable;
    singBox = systemConfig.services.sing-box.enable;
    wireshark = systemConfig.programs.wireshark.enable;
    openssh = systemConfig.services.openssh.enable;
  };

  gaming = {
    steam = systemConfig.programs.steam.enable;
    gamescope = systemConfig.programs.gamescope.enable;
    gamemode = systemConfig.programs.gamemode.enable;
    ntsync = builtins.elem "ntsync" systemConfig.boot.kernelModules;
    dynamicBoost = systemConfig.hardware.nvidia.dynamicBoost.enable;
  };

  media = {
    pipewire = systemConfig.services.pipewire.enable;
    rnnoise = home.xdg.configFile ? "pipewire/pipewire.conf.d/99-rnnoise.conf";
    mpv = home.programs.mpv.enable;
  };

  toolchain = {
    go = pkgs.go.version;
    rust = pkgs.rustc.version;
    node = pkgs.nodejs.version;
    python = pkgs.python3.version;
    zig = pkgs.zig.version;
    java = pkgs.openjdk17.version;
    koka = pkgs.koka.version;
    nixfmt = pkgs.nixfmt.version;
  };
}

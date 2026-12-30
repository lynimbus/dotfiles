# The data behind the overview desktop app: what this flake installs and how it
# is configured, read out of the evaluated configuration rather than restated by
# hand. The app evaluates this file directly on launch and on Refresh.
#
# Packages are classified automatically into the same scenario folders under
# modules/<scenario>/ that declare them (using NixOS/Home Manager module
# definition locations), so adding or moving a module reaches the page on the
# next refresh without maintaining a manual list here.
{
  self,
  inputs,
  includeIcons ? true,
}:
let
  repoSrc = toString self;
  nixpkgsSrc = toString inputs.nixpkgs;
  hostName = builtins.head (builtins.attrNames self.nixosConfigurations);
  nixos = self.nixosConfigurations.${hostName};
  system = nixos.pkgs.stdenv.hostPlatform.system;
  pkgs = self.legacyPackages.${system};
  inherit (pkgs) lib;
  systemConfig = nixos.config;
  userName = builtins.head (builtins.attrNames systemConfig.home-manager.users);
  home = systemConfig.home-manager.users.${userName};
  hmOpts = nixos.options.home-manager.users.valueMeta.attrs.${userName}.configuration.options;

  # Extract scenario name and repo-relative module path from a module file path
  # inside this flake's modules/<scenario>/ tree.
  modulesPrefix = repoSrc + "/modules/";

  originOf =
    file:
    if lib.hasPrefix modulesPrefix file then
      let
        rel = lib.removePrefix modulesPrefix file;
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
    lib.findFirst (origin: origin != null) null (
      map (def: originOf def.file) (opt.definitionsWithLocations or [ ])
    );

  originFromProgramEnable =
    programName:
    if
      programName != null
      && programName != ""
      && hmOpts.programs ? ${programName}
      && hmOpts.programs.${programName} ? enable
    then
      originFromEnable hmOpts.programs.${programName}.enable
    else
      null;

  # Resolve the owning modules/<scenario>/ file for each home.packages
  # definition in 4-tier fallback order:
  # 1. Directly from a module in this repo's modules/<scenario>/ tree
  # 2. Via the HM programs.<name>.enable matching the module filename
  # 3. Via xdg.mimeApps.enable for HM's mime.nix module
  # 4. Via programs.<name>.enable matching the first package's pname/name
  originForDef =
    definition:
    let
      direct = originOf definition.file;
      progMatch = builtins.match ".*/modules/programs/([^/.]+)(\\.nix)?" definition.file;
      progName = if progMatch == null then null else builtins.head progMatch;
      fromProg = originFromProgramEnable progName;
      fromMime =
        if builtins.match ".*/modules/misc/xdg/mime\\.nix" definition.file != null then
          originFromEnable hmOpts.xdg.mimeApps.enable
        else
          null;
      fromFirstPkg =
        if definition.value != [ ] then
          let
            firstPkg = builtins.head definition.value;
            firstPkgName = if builtins.isAttrs firstPkg then firstPkg.pname or firstPkg.name or "" else "";
          in
          originFromProgramEnable firstPkgName
        else
          null;
    in
    lib.findFirst (origin: origin != null) null [
      direct
      fromProg
      fromMime
      fromFirstPkg
    ];

  originFromNixosEnable =
    group: name:
    if
      name != null
      && name != ""
      && builtins.isAttrs group
      && group ? ${name}
      && builtins.isAttrs group.${name}
      && group.${name} ? enable
    then
      originFromEnable group.${name}.enable
    else
      null;

  # Resolve the owning modules/<scenario>/ file for each NixOS
  # environment.systemPackages definition. Unattributed NixOS base closure
  # packages return null so they are excluded from the Overview catalog.
  originForSystemDef =
    definition:
    let
      direct = originOf definition.file;
      progMatch = builtins.match ".*/modules/programs/(.*/)?([^/.]+)(\\.nix)?" definition.file;
      progName = if progMatch == null then null else builtins.elemAt progMatch 1;
      fromProg = originFromNixosEnable nixos.options.programs progName;

      virtMatch = builtins.match ".*/modules/virtualisation/(.*/)?([^/.]+)(\\.nix)?" definition.file;
      virtName = if virtMatch == null then null else builtins.elemAt virtMatch 1;
      fromVirt = originFromNixosEnable nixos.options.virtualisation virtName;

      svcMatch = builtins.match ".*/modules/services/(.*/)?([^/.]+)(\\.nix)?" definition.file;
      svcName = if svcMatch == null then null else builtins.elemAt svcMatch 1;
      fromSvc = originFromNixosEnable nixos.options.services svcName;

      firstPkgName =
        if builtins.isList definition.value && definition.value != [ ] then
          let
            firstPkg = builtins.head definition.value;
          in
          if builtins.isAttrs firstPkg then firstPkg.pname or firstPkg.name or "" else ""
        else
          "";
      fromFirstProg = originFromNixosEnable nixos.options.programs firstPkgName;
      fromFirstVirt = originFromNixosEnable nixos.options.virtualisation firstPkgName;
      fromFirstSvc = originFromNixosEnable nixos.options.services firstPkgName;
    in
    lib.findFirst (origin: origin != null) null [
      direct
      fromProg
      fromVirt
      fromSvc
      fromFirstProg
      fromFirstVirt
      fromFirstSvc
    ];

  systemDefsWithOrigin = builtins.concatMap (
    definition:
    let
      origin = originForSystemDef definition;
    in
    if origin == null || !builtins.isList definition.value then
      [ ]
    else
      builtins.concatMap (
        pkg:
        if builtins.isAttrs pkg then
          [
            {
              inherit pkg origin;
            }
          ]
        else
          [ ]
      ) definition.value
  ) nixos.options.environment.systemPackages.definitionsWithLocations;

  # Some NixOS program modules (e.g. programs.gamescope with capSysNice = true)
  # expose their binary via security.wrappers instead of environment.systemPackages.
  # Include any flake-enabled nixos.options.programs.<name> that declares a derivation
  # in programs.<name>.package so those user-enabled programs appear in Overview too.
  enabledNixosProgramDefs = builtins.concatMap (
    name:
    let
      cfg = systemConfig.programs.${name} or { };
      origin = originFromNixosEnable nixos.options.programs name;
      pkg = cfg.package or null;
    in
    if
      origin != null && (cfg.enable or false) && builtins.isAttrs pkg && (pkg.type or "") == "derivation"
    then
      [
        {
          inherit pkg origin;
        }
      ]
    else
      [ ]
  ) (builtins.attrNames nixos.options.programs);

  allSystemDefsWithOrigin = systemDefsWithOrigin ++ enabledNixosProgramDefs;

  systemOriginMap = builtins.listToAttrs (
    map (entry: {
      name = entry.pkg.pname or entry.pkg.name or "?";
      value = entry.origin;
    }) allSystemDefsWithOrigin
  );

  originMap = builtins.listToAttrs (
    builtins.concatMap (
      definition:
      let
        origin = originForDef definition;
      in
      if origin == null then
        [ ]
      else
        builtins.concatMap (
          pkg:
          if builtins.isAttrs pkg then
            [
              {
                # Fallback to "?" for unnamed derivations so listToAttrs always
                # receives a valid string key without matching pkgInfo's "unknown".
                name = pkg.pname or pkg.name or "?";
                value = origin;
              }
            ]
          else
            [ ]
        ) definition.value
    ) hmOpts.home.packages.definitionsWithLocations
  );

  # Local derivations are detected directly from their definition path inside
  # this flake (covering pkgs/* and inline modules/* derivations like memo or
  # hy-mt2-server), with bumpMatrix pnames as a fallback if position is absent.
  localBumpSet = builtins.listToAttrs (
    map (name: {
      name = pkgs.${name}.pname or pkgs.${name}.name or name;
      value = true;
    }) (builtins.attrNames pkgs.bumpMatrix)
  );

  isLocalDrv =
    drv:
    let
      pos = (drv.meta or { }).position or "";
      pname = drv.pname or drv.name or "";
    in
    (pos != "" && lib.hasPrefix repoSrc pos) || localBumpSet ? ${pname};

  # home-manager's own build-time scaffolding lands in home.packages too
  # (session variables, a manpage, empty MIME and font directories). None of it
  # is a program the user starts, so the page does not show it.
  isInternal =
    pname: builtins.match "(dummy-.*|hm-session-vars.*|home-configuration-.*)" pname != null;

  inherit (import ./sections.nix) sectionOrder sectionLabels;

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
      out = drv.outPath or null;
      firstIconInDir =
        dir:
        let
          full = out + "/share/icons/hicolor/" + dir;
          names = if builtins.pathExists full then builtins.attrNames (builtins.readDir full) else [ ];
        in
        if names != [ ] then full + "/" + builtins.head names else null;
    in
    if out == null then
      null
    else
      lib.findFirst (path: path != null) null (map firstIconInDir iconCandidates);

  normalizePosition =
    drv:
    let
      raw = (drv.meta or { }).position or null;
      pos = if builtins.isString raw && raw != "" then raw else null;
    in
    if pos == null then
      null
    else if lib.hasPrefix (repoSrc + "/") pos then
      lib.removePrefix (repoSrc + "/") pos
    else if lib.hasPrefix (nixpkgsSrc + "/") pos then
      lib.removePrefix (nixpkgsSrc + "/") pos
    else
      null;

  findMainProgram =
    drv:
    let
      raw = (drv.meta or { }).mainProgram or null;
    in
    if builtins.isString raw && raw != "" then raw else null;

  findPrograms =
    drv:
    let
      mainProg = findMainProgram drv;
      binDrv = if builtins.isAttrs (drv.bin or null) then drv.bin else drv;
      out = binDrv.outPath or drv.outPath or null;
      binDir = if builtins.isString out && out != "" then out + "/bin" else null;
      binEntries =
        if binDir != null && builtins.pathExists (binDir + "/.") then builtins.readDir binDir else { };
      fromStore = builtins.attrNames (
        lib.filterAttrs (name: kind: !lib.hasPrefix "." name && kind != "directory") binEntries
      );
      raw = if fromStore != [ ] then fromStore else lib.optional (mainProg != null) mainProg;
    in
    lib.unique (builtins.sort builtins.lessThan raw);

  findDesktopId =
    drv:
    let
      out = drv.outPath or null;
      pname = drv.pname or drv.name or "";
      appsDir = out + "/share/applications";
      entries = if out != null && builtins.pathExists appsDir then builtins.readDir appsDir else { };
      isHiddenEntry =
        path:
        let
          lines = lib.splitString "\n" (builtins.readFile path);
        in
        builtins.any (
          line:
          builtins.match "[[:space:]]*(NoDisplay|Hidden)[[:space:]]*=[[:space:]]*true[[:space:]\r]*" line
          != null
        ) lines;
      visible = builtins.filter (
        name:
        let
          entryType = entries.${name};
          full = appsDir + "/" + name;
        in
        (entryType == "regular" || entryType == "symlink")
        && lib.hasSuffix ".desktop" name
        && builtins.pathExists full
        && !(isHiddenEntry full)
      ) (builtins.attrNames entries);
      preferred = "${pname}.desktop";
    in
    if builtins.elem preferred visible then
      preferred
    else if visible != [ ] then
      builtins.head visible
    else
      null;

  pkgInfo =
    scope: originLookup: drv:
    let
      pname = drv.pname or drv.name or "unknown";
      meta = drv.meta or { };
      origin =
        originLookup.${pname} or {
          scenario = "core";
          module = null;
        };
      licences =
        if meta.license or null == null then
          [ ]
        else
          map (l: l.shortName or l.spdxId or "unknown") (lib.toList meta.license);
    in
    {
      inherit pname scope;
      version = drv.version or null;
      description = meta.description or null;
      homepage = meta.homepage or null;
      license = licences;
      local = isLocalDrv drv;
      section = origin.scenario;
      module = origin.module;
      icon = if includeIcons then findIcon drv else null;
      position = normalizePosition drv;
      mainProgram = findMainProgram drv;
      programs =
        if includeIcons then
          findPrograms drv
        else
          lib.optional (findMainProgram drv != null) (findMainProgram drv);
      desktopId = if includeIcons then findDesktopId drv else null;
    };

  # A package is reachable from more than one module (fish arrives with zoxide
  # and with home-manager's own list), and the page shows one card per app.
  # builtins.listToAttrs keeps the first entry for each pname, and sorting by
  # the original index restores input order after attrValues sorts by key.
  dedupe =
    list:
    let
      indexed = lib.imap0 (index: item: {
        name = item.pname;
        value = {
          inherit index item;
        };
      }) list;
      unique = builtins.attrValues (builtins.listToAttrs indexed);
    in
    map (entry: entry.item) (builtins.sort (a: b: a.index < b.index) unique);

  homePackages = builtins.filter (p: !isInternal p.pname) (
    dedupe (map (pkgInfo "home" originMap) home.home.packages)
  );

  systemPackages = builtins.filter (p: !isInternal p.pname) (
    dedupe (map (entry: pkgInfo "system" systemOriginMap entry.pkg) allSystemDefsWithOrigin)
  );

  systemPkgByName = builtins.listToAttrs (
    map (p: {
      name = p.pname;
      value = p;
    }) systemPackages
  );

  homePkgSet = builtins.listToAttrs (
    map (p: {
      name = p.pname;
      value = true;
    }) homePackages
  );

  mergedHomePackages = map (
    p:
    if systemPkgByName ? ${p.pname} then
      let
        sysPkg = systemPkgByName.${p.pname};
      in
      p
      // {
        scope = "both";
        module = if p.module != null then p.module else sysPkg.module;
        section = if p.module != null then p.section else sysPkg.section;
      }
    else
      p
  ) homePackages;

  onlySystemPackages = builtins.filter (p: !(homePkgSet ? ${p.pname})) systemPackages;

  packages = mergedHomePackages ++ onlySystemPackages;

  # Safely format option default values without ever failing nix eval on
  # derivations, functions, or unserializable structures.
  formatDefaultVal =
    val:
    let
      tried = builtins.tryEval (
        if val == null then
          "null"
        else if builtins.isBool val then
          if val then "true" else "false"
        else if builtins.isInt val || builtins.isFloat val then
          toString val
        else if builtins.isString val then
          builtins.toJSON val
        else if builtins.isList val then
          if val == [ ] then
            "[ ]"
          else if
            builtins.length val <= 6
            && builtins.all (x: builtins.isString x || builtins.isInt x || builtins.isBool x) val
          then
            "[ " + lib.concatStringsSep " " (map formatDefaultVal val) + " ]"
          else
            "[ ... ]"
        else if builtins.isAttrs val then
          if val ? _type && val._type == "literalExpression" && val ? text then
            val.text
          else if val ? type && val.type == "derivation" then
            "<derivation>"
          else if val == { } then
            "{ }"
          else
            "{ ... }"
        else if builtins.isFunction val then
          "<function>"
        else
          ""
      );
    in
    if tried.success && builtins.isString tried.value then tried.value else "";

  extractText =
    v:
    let
      tried = builtins.tryEval (
        if builtins.isString v then
          v
        else if builtins.isAttrs v && v ? text && builtins.isString v.text then
          v.text
        else
          ""
      );
    in
    if tried.success then lib.strings.trim tried.value else "";

  extractOptionMeta =
    rootOpts: scope: attrPath:
    let
      opt = lib.attrByPath attrPath null rootOpts;
      typeTry = builtins.tryEval (
        if builtins.isAttrs opt && opt ? type && builtins.isAttrs opt.type && opt.type ? description then
          toString opt.type.description
        else
          ""
      );
      defaultStr =
        if !builtins.isAttrs opt then
          ""
        else if opt ? defaultText then
          extractText opt.defaultText
        else if opt ? default then
          formatDefaultVal opt.default
        else
          "";
      descStr = if builtins.isAttrs opt && opt ? description then extractText opt.description else "";
    in
    {
      path = lib.concatStringsSep "." attrPath;
      inherit scope;
      type = if typeTry.success then lib.strings.trim typeTry.value else "";
      default = defaultStr;
      description = descStr;
    };

  nixosOpt = extractOptionMeta nixos.options "nixos";
  hmOpt = extractOptionMeta hmOpts "home-manager";

  optionMeta = {
    "core.kernel" = nixosOpt [
      "boot"
      "kernelPackages"
    ];
    "core.bootloader" = nixosOpt [
      "boot"
      "loader"
      "systemd-boot"
      "enable"
    ];
    "core.timezone" = nixosOpt [
      "time"
      "timeZone"
    ];
    "core.locale" = nixosOpt [
      "i18n"
      "defaultLocale"
    ];
    "core.etcOverlay" = nixosOpt [
      "system"
      "etc"
      "overlay"
      "enable"
    ];
    "core.zramSwap" = nixosOpt [
      "zramSwap"
      "enable"
    ];
    "core.nixLd" = nixosOpt [
      "programs"
      "nix-ld"
      "enable"
    ];
    "core.comma" = nixosOpt [
      "programs"
      "comma"
      "enable"
    ];
    "core.nh" = nixosOpt [
      "programs"
      "nh"
      "enable"
    ];

    "fish.enable" = hmOpt [
      "programs"
      "fish"
      "enable"
    ];
    "fish.aliases" = hmOpt [
      "programs"
      "fish"
      "shellAliases"
    ];
    "fish.init" = hmOpt [
      "programs"
      "fish"
      "interactiveShellInit"
    ];

    "ghostty.enable" = hmOpt [
      "programs"
      "ghostty"
      "enable"
    ];
    "ghostty.settings" = hmOpt [
      "programs"
      "ghostty"
      "settings"
    ];

    "zoxide.enable" = hmOpt [
      "programs"
      "zoxide"
      "enable"
    ];
    "zoxide.options" = hmOpt [
      "programs"
      "zoxide"
      "options"
    ];

    "git.enable" = hmOpt [
      "programs"
      "git"
      "enable"
    ];
    "git.settings" = hmOpt [
      "programs"
      "git"
      "settings"
    ];

    "jujutsu.enable" = hmOpt [
      "programs"
      "jujutsu"
      "enable"
    ];
    "jujutsu.settings" = hmOpt [
      "programs"
      "jujutsu"
      "settings"
    ];

    "direnv.enable" = hmOpt [
      "programs"
      "direnv"
      "enable"
    ];
    "direnv.nix-direnv" = hmOpt [
      "programs"
      "direnv"
      "nix-direnv"
      "enable"
    ];

    "ssh.enable" = hmOpt [
      "programs"
      "ssh"
      "enable"
    ];
    "ssh.hosts" = hmOpt [
      "programs"
      "ssh"
      "settings"
    ];

    "desktop.compositors" = hmOpt [
      "programs"
      "umbriel"
      "enable"
    ];
    "desktop.shell" = hmOpt [
      "programs"
      "noctalia"
      "enable"
    ];
    "desktop.greeter" = nixosOpt [
      "services"
      "displayManager"
      "noctalia-greeter"
      "enable"
    ];
    "desktop.inputMethod" = nixosOpt [
      "i18n"
      "inputMethod"
      "type"
    ];
    "desktop.sessionVariables" = hmOpt [
      "home"
      "sessionVariables"
    ];
    "desktop.userServices" = hmOpt [
      "systemd"
      "user"
      "services"
    ];
    "desktop.userTimers" = hmOpt [
      "systemd"
      "user"
      "timers"
    ];
    "desktop.fonts" = nixosOpt [
      "fonts"
      "packages"
    ];

    "ai.docker" = nixosOpt [
      "virtualisation"
      "docker"
      "enable"
    ];
    "ai.hyMt2" = hmOpt [
      "systemd"
      "user"
      "services"
    ];

    "gaming.steam" = nixosOpt [
      "programs"
      "steam"
      "enable"
    ];
    "gaming.gamescope" = nixosOpt [
      "programs"
      "gamescope"
      "enable"
    ];
    "gaming.gamemode" = nixosOpt [
      "programs"
      "gamemode"
      "enable"
    ];
    "gaming.ntsync" = nixosOpt [
      "boot"
      "kernelModules"
    ];
    "gaming.dynamicBoost" = nixosOpt [
      "hardware"
      "nvidia"
      "dynamicBoost"
      "enable"
    ];

    "media.pipewire" = nixosOpt [
      "services"
      "pipewire"
      "enable"
    ];
    "media.rnnoise" = hmOpt [
      "xdg"
      "configFile"
    ];
    "media.mpv" = hmOpt [
      "programs"
      "mpv"
      "enable"
    ];

    "network.networkManager" = nixosOpt [
      "networking"
      "networkmanager"
      "enable"
    ];
    "network.singBox" = nixosOpt [
      "services"
      "sing-box"
      "enable"
    ];
    "network.openssh" = nixosOpt [
      "services"
      "openssh"
      "enable"
    ];

    "toolchain" = hmOpt [
      "home"
      "packages"
    ];
  };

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
    nixpkgsRev = inputs.nixpkgs.shortRev or "unknown";
    nixpkgsFullRev = inputs.nixpkgs.rev or inputs.nixpkgs.shortRev or "unknown";
    homeManagerRev = inputs.home-manager.shortRev or "unknown";
    packageCount = builtins.length packages;
    localCount = builtins.length (builtins.filter (p: p.local) packages);
    systemCount = builtins.length (
      builtins.filter (p: p.scope == "system" || p.scope == "both") packages
    );
  };

  inherit sections optionMeta;
  total = builtins.length (builtins.concatMap (section: section.items) sections);

  core = {
    kernel = "${systemConfig.boot.kernelPackages.kernel.pname or "linux"} ${
      systemConfig.boot.kernelPackages.kernel.version or ""
    }";
    # bootloader is a token, not a phrase: the app words it in whichever
    # language is selected, so no English leaks into the data.
    bootloader =
      if systemConfig.boot.loader.systemd-boot.enable then
        if systemConfig.boot.loader.systemd-boot.bootCounting.enable then
          "systemd-boot-boot-counting"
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
    hyMt2 = home.systemd.user.services ? hy-mt2-server;
  };

  network = {
    networkManager = systemConfig.networking.networkmanager.enable;
    singBox = systemConfig.services.sing-box.enable;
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
    nixfmt = pkgs.nixfmt.version;
  };
}

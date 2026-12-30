{
  self,
  inputs,
  pkgs,
  lib,
  hostname,
  username,
  helpers,
}:

let
  modulesDir = self + "/modules";
  modulesRoot = "${toString modulesDir}/";

  collectImports =
    let
      normalizeModulePath =
        modulePath:
        let
          pathStr = toString modulePath;
        in
        if builtins.pathExists (modulePath + "/default.nix") then "${pathStr}/default.nix" else pathStr;
      dummyArgs =
        fn:
        builtins.mapAttrs (
          name: _:
          if name == "lib" then
            lib
          else if name == "inputs" then
            inputs
          else if name == "pkgs" then
            pkgs
          else if name == "config" then
            { }
          else
            ""
        ) (builtins.functionArgs fn);
      visitModule =
        moduleFile:
        let
          imported = import moduleFile;
          evaluated = if builtins.isFunction imported then imported (dummyArgs imported) else imported;
          childPaths = builtins.filter (
            childPath: builtins.isPath childPath && lib.hasPrefix modulesRoot (toString childPath)
          ) (evaluated.imports or [ ]);
        in
        [ moduleFile ]
        ++ builtins.concatMap (childPath: visitModule (normalizeModulePath childPath)) childPaths;
    in
    visitModule (toString (self + "/modules/default.nix"));

  wiringFailures =
    map (moduleFile: "modules/default.nix does not reach ${helpers.stripSelf moduleFile}")
      (
        builtins.filter (moduleFile: !(builtins.elem moduleFile collectImports)) (
          helpers.nixFilesUnder modulesDir
        )
      );

  nixosCfg = self.nixosConfigurations.${hostname};
  homeCfg = nixosCfg.config.home-manager.users.${username};
  hmOpts = nixosCfg.options.home-manager.users.valueMeta.attrs.${username}.configuration.options;
  pkgDefs = hmOpts.home.packages.definitionsWithLocations;
  isRepoModule = filePath: lib.hasPrefix "${toString self}/modules/" (toString filePath);
  hmManagedPkgs = builtins.concatMap (
    definition:
    if !(isRepoModule definition.file) then
      map (pkg: pkg.pname or pkg.name or "") definition.value
    else
      [ ]
  ) pkgDefs;
  dupHomePkgFailures = builtins.concatMap (
    definition:
    if isRepoModule definition.file then
      builtins.concatMap (
        pkg:
        let
          pkgName = pkg.pname or pkg.name or "";
        in
        lib.optional (pkgName != "" && builtins.elem pkgName hmManagedPkgs)
          "${helpers.stripSelf definition.file}: '${pkgName}' in home.packages duplicates a package already installed by a Home Manager module"
      ) definition.value
    else
      [ ]
  ) pkgDefs;

  system = pkgs.stdenv.hostPlatform.system;
  nixosUsesSharedPkgs =
    nixosCfg.options.nixpkgs.pkgs.isDefined
    && builtins.any (
      file: lib.hasSuffix "/flake.nix" (toString file)
    ) nixosCfg.options.nixpkgs.pkgs.files;
  sharedPkgsFailures =
    lib.optional (!nixosUsesSharedPkgs)
      "flake.nix: nixosConfigurations.${hostname} must set nixpkgs.pkgs to share the top-level pkgs instance"
    ++ lib.optional (
      nixosCfg.pkgs.stdenv.hostPlatform.system != system
    ) "flake.nix: nixosConfigurations.${hostname}.pkgs system does not match top-level pkgs"
    ++ lib.optional (
      (nixosCfg.pkgs.config.allowUnfree or false) != (pkgs.config.allowUnfree or false)
    ) "flake.nix: nixosConfigurations.${hostname}.pkgs.config.allowUnfree does not match top-level pkgs"
    ++ lib.optional (
      nixosCfg.pkgs.overview.drvPath != pkgs.overview.drvPath
    ) "flake.nix: nixosConfigurations.${hostname}.pkgs.overview does not match top-level pkgs.overview"
    ++ lib.optional (
      self.formatter.${system}.drvPath != pkgs.nixfmt-tree.drvPath
    ) "flake.nix: formatter.${system} must reuse top-level pkgs.nixfmt-tree";

  firewallCfg = nixosCfg.config.networking.firewall;
  radminTrusted = builtins.elem "radminvpn0" firewallCfg.trustedInterfaces;
  blackholeRule = "-i docker0 -s 172.17.0.0/16 -j MARK --set-xmark 0x2024/0x2027";
  blackholeScoped = lib.hasInfix blackholeRule firewallCfg.extraCommands;
  radminTrustedMsg = "modules/network/radmin-vpn.nix: radminvpn0 must not be in trustedInterfaces";
  blackholeScopeMsg = "modules/ai/blackhole.nix: scope 0x2024/0x2027 mark rule to -i docker0";
  firewallFailures =
    lib.optional radminTrusted radminTrustedMsg
    ++ lib.optional (!blackholeScoped) blackholeScopeMsg;

  liveFilesForced = builtins.deepSeq (builtins.attrNames homeCfg.home.file) (
    builtins.deepSeq (builtins.attrNames homeCfg.xdg.configFile) (
      builtins.deepSeq (builtins.attrNames homeCfg.xdg.dataFile) true
    )
  );
in
{
  moduleFailures = wiringFailures ++ dupHomePkgFailures ++ sharedPkgsFailures ++ firewallFailures;
  inherit liveFilesForced;
}

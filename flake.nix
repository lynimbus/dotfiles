{
  description = "lynimbus's nixos flake configuration";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";

    home-manager = {
      url = "github:nix-community/home-manager";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    nixos-hardware = {
      url = "github:NixOS/nixos-hardware";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    linuxqq-wayland-fix = {
      url = "github:SHORiN-KiWATA/linuxqq-wayland-fix";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    mac-style-plymouth = {
      url = "github:SergioRibera/s4rchiso-plymouth-theme";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    umbriel.url = "github:noctalia-dev/umbriel/cachix";

    noctalia.url = "github:noctalia-dev/noctalia/cachix";

    noctalia-greeter.url = "github:noctalia-dev/noctalia-greeter/cachix";

    luciole.url = "github:noctalia-dev/luciole/cachix";

    # modules/core/comma.nix uses the comma wrapper that carries a prebuilt
    # nix-index database, so ", foo" resolves a program name without building an
    # index.
    nix-index-database = {
      url = "github:nix-community/nix-index-database";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    # modules/core/boot.nix takes its kernel from here. The `release` branch is
    # the one this project builds on its own Hydra and pushes to the cache in
    # modules/core/nix.nix, so the kernel downloads instead of compiling. Its
    # nixpkgs input is deliberately not followed: the kernel patches and the
    # cached builds both assume the revision this flake pins.
    nix-cachyos-kernel.url = "github:xddxdd/nix-cachyos-kernel/release";

    magpie-releases = {
      url = "github:yetone/magpie-releases";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    pi = {
      url = "github:earendil-works/pi";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    inputs@{
      self,
      nixpkgs,
      home-manager,
      ...
    }:
    let
      system = "x86_64-linux";
      hostname = "nixos";
      username = "lynimbus";
      email = "128837704+lynimbus@users.noreply.github.com";

      homeDirectory = "/home/${username}";
      repoRoot = "${homeDirectory}/dotfiles";

      sshKey = "${homeDirectory}/.ssh/id_ed25519";
      sshPublicKey = "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAID7ZlQ/cZQv/nZO1tdGoaYX8yNUXHsPyzMrstAqdsA48";

      local = import ./overlay.nix {
        inherit repoRoot;
        lib = nixpkgs.lib;
      };

      # Single source of truth for nixpkgs config and overlays shared between
      # legacyPackages/packages (fast per-package eval and nix-update) and the
      # NixOS module fixpoint.
      nixpkgsConfig = {
        allowUnfree = true;
      };

      overlays = [
        local.overlay
        inputs.magpie-releases.overlays.default
        inputs.pi.overlays.default
      ];

      pkgs = import nixpkgs {
        inherit system overlays;
        config = nixpkgsConfig;
      };

      # One set of arguments for NixOS and Home Manager modules, so a value
      # reaches whichever module needs it without a second list to maintain.
      moduleArgs = {
        inherit
          inputs
          hostname
          username
          email
          homeDirectory
          repoRoot
          sshKey
          sshPublicKey
          ;
      };
    in
    {
      # Direct local packages so `nix build .#<pkg>` works for any derivation in pkgs/.
      packages.${system} = nixpkgs.lib.filterAttrs (_: nixpkgs.lib.isDerivation) (
        builtins.listToAttrs (
          map (name: {
            inherit name;
            value = pkgs.${name};
          }) local.names
        )
      );

      # nix-update rewrites a package through this attribute path, and
      # `nix build .#legacyPackages.${system}.<pkg>` builds one package on its
      # own without evaluating the full NixOS module fixpoint.
      legacyPackages.${system} = pkgs // {
        # Per package, the nix-update flags its file declares in passthru.bump,
        # or null for a package that does not track a release of its own.
        # scripts/bump-packages.sh reads this, so adding a package never means
        # editing the script.
        bumpMatrix = builtins.listToAttrs (
          map (name: {
            inherit name;
            value = pkgs.${name}.passthru.bump or null;
          }) local.names
        );
      };

      nixosConfigurations.${hostname} = nixpkgs.lib.nixosSystem {
        specialArgs = moduleArgs;
        modules = [
          {
            nixpkgs = {
              config = nixpkgsConfig;
              inherit overlays;
            };
          }
          home-manager.nixosModules.home-manager
          {
            home-manager.useGlobalPkgs = true;
            home-manager.useUserPackages = true;
            home-manager.extraSpecialArgs = moduleArgs;
            home-manager.backupFileExtension = "old";
            home-manager.overwriteBackup = true;
          }
          ./modules
        ];
      };

      checks.${system} =
        let
          lib = nixpkgs.lib;
          pkgDerivations = self.packages.${system};
          knownBumpPrefixes = [
            "--bump-maven="
            "--bump-manifest="
            "--bump-app-manifest="
          ];
          invariantFailures = builtins.concatMap (
            name:
            let
              drv = pkgDerivations.${name};
              bump = drv.passthru.bump or null;
              bumpValidList = bump == null || (builtins.isList bump && builtins.all builtins.isString bump);
              bumpList = if bump != null && bumpValidList then bump else [ ];
              unknownBumpFlags = builtins.filter (
                f: lib.hasPrefix "--bump-" f && !(builtins.any (p: lib.hasPrefix p f) knownBumpPrefixes)
              ) bumpList;
              hasAppManifest = builtins.any (lib.hasPrefix "--bump-app-manifest=") bumpList;
              src = drv.src or null;
              isFetchUrl = src != null && (src ? url) && !(src ? rev) && !(src ? tag);
              pos = (drv.meta or { }).position or "";
              srcPos = builtins.unsafeGetAttrPos "src" drv;
              expectedFile = "/pkgs/${name}.nix";
              expectedPos = "${expectedFile}:";
            in
            lib.optional ((drv.pname or drv.name or "") == "") "${name}: missing pname/name"
            ++ lib.optional (
              (drv.version or null) != null && (drv.pname or "") == ""
            ) "${name}: versioned derivation must set pname"
            ++ lib.optional (((drv.meta or { }).description or "") == "") "${name}: missing meta.description"
            ++ lib.optional (!bumpValidList) "${name}: passthru.bump must be a list of strings or null"
            ++ lib.optional (
              drv ? passthru && drv.passthru ? updateScript
            ) "${name}: use passthru.bump instead of passthru.updateScript"
            ++ lib.optional (
              unknownBumpFlags != [ ]
            ) "${name}: unknown --bump-* flag(s): ${lib.concatStringsSep ", " unknownBumpFlags}"
            ++ lib.optional (
              hasAppManifest && (drv.passthru.buildId or "") == ""
            ) "${name}: --bump-app-manifest requires non-empty passthru.buildId"
            ++ lib.optional (
              bump != null && !(lib.hasInfix expectedPos pos)
            ) "${name}: meta.position (${pos}) must point into pkgs/${name}.nix for nix-update"
            ++ lib.optional (
              bump != null && srcPos != null && !(lib.hasSuffix expectedFile srcPos.file)
            ) "${name}: src position (${srcPos.file}) must point into pkgs/${name}.nix for nix-update"
            ++ lib.optional (
              bump != null && bumpValidList && isFetchUrl && !(builtins.elem "--build" bumpList)
            ) "${name}: fetchurl package with passthru.bump must include \"--build\""
          ) (builtins.attrNames pkgDerivations);

          nixFilesUnder =
            dir:
            map toString (
              builtins.filter (p: lib.hasSuffix ".nix" (toString p)) (lib.filesystem.listFilesRecursive dir)
            );

          modulesRoot = "${toString ./modules}/";
          collectImports =
            let
              norm =
                p:
                let
                  s = toString p;
                in
                if builtins.pathExists (p + "/default.nix") then "${s}/default.nix" else s;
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
              go =
                file:
                let
                  raw = import file;
                  val = if builtins.isFunction raw then raw (dummyArgs raw) else raw;
                  children = builtins.filter (p: builtins.isPath p && lib.hasPrefix modulesRoot (toString p)) (
                    val.imports or [ ]
                  );
                in
                [ file ] ++ builtins.concatMap (p: go (norm p)) children;
            in
            go (toString ./modules/default.nix);

          stripSelf = p: lib.removePrefix "${toString self}/" p;
          wiringFailures = map (p: "modules/default.nix does not reach ${stripSelf p}") (
            builtins.filter (p: !(builtins.elem p collectImports)) (nixFilesUnder ./modules)
          );

          homeCfg = self.nixosConfigurations.${hostname}.config.home-manager.users.${username};
          hmOpts =
            self.nixosConfigurations.${hostname}.options.home-manager.users.valueMeta.attrs.${username}.configuration.options;
          pkgDefs = hmOpts.home.packages.definitionsWithLocations;
          isRepoModule = f: lib.hasPrefix "${toString self}/modules/" (toString f);
          hmManagedPkgs = builtins.concatMap (
            d: if !(isRepoModule d.file) then map (p: p.pname or p.name or "") d.value else [ ]
          ) pkgDefs;
          dupHomePkgFailures = builtins.concatMap (
            d:
            if isRepoModule d.file then
              builtins.concatMap (
                p:
                let
                  n = p.pname or p.name or "";
                in
                lib.optional (n != "" && builtins.elem n hmManagedPkgs)
                  "${stripSelf (toString d.file)}: '${n}' in home.packages duplicates a package already installed by a Home Manager module"
              ) d.value
            else
              [ ]
          ) pkgDefs;
          liveFilesForced = builtins.deepSeq (builtins.attrNames homeCfg.home.file) (
            builtins.deepSeq (builtins.attrNames homeCfg.xdg.configFile) (
              builtins.deepSeq (builtins.attrNames homeCfg.xdg.dataFile) true
            )
          );
        in
        {
          formatting = pkgs.runCommandLocal "check-formatting" { nativeBuildInputs = [ pkgs.nixfmt ]; } ''
            find ${self} -name '*.nix' -print0 | xargs -0 nixfmt --check
            touch $out
          '';

          deadnix = pkgs.runCommandLocal "check-deadnix" { nativeBuildInputs = [ pkgs.deadnix ]; } ''
            deadnix --fail ${self}
            touch $out
          '';

          shellcheck = pkgs.runCommandLocal "check-shellcheck" { nativeBuildInputs = [ pkgs.shellcheck ]; } ''
            cd ${self}
            find scripts pkgs modules -name '*.sh' -print0 | xargs -0 shellcheck
            touch $out
          '';

          pkg-invariants = pkgs.runCommandLocal "check-pkg-invariants" { } (
            if invariantFailures == [ ] then
              "touch $out"
            else
              ''
                cat >&2 <<'EOF'
                Package invariant check failed:
                ${lib.concatStringsSep "\n" invariantFailures}
                EOF
                exit 1
              ''
          );

          repo-hygiene =
            assert liveFilesForced;
            pkgs.runCommandLocal "check-repo-hygiene" { nativeBuildInputs = [ pkgs.python3 ]; } (
              if wiringFailures != [ ] || dupHomePkgFailures != [ ] then
                ''
                  cat >&2 <<'EOF'
                  Module hygiene check failed:
                  ${lib.concatStringsSep "\n" (wiringFailures ++ dupHomePkgFailures)}
                  EOF
                  exit 1
                ''
              else
                ''
                  python3 - "${self}" "${username}" <<'PY'
                  import json, pathlib, re, sys, tomllib

                  root = pathlib.Path(sys.argv[1])
                  username = sys.argv[2]
                  errors = []

                  # 1. No markdown TODO / MEMORY drift files or stray agent rule files, and cap AGENTS.md size.
                  forbidden = {"todo.md", "tasks.md", "memory.md", "claude.md", ".cursorrules"}
                  for p in sorted(root.rglob("*")):
                      if p.is_file() and (
                          p.name.lower() in forbidden
                          or ".cursor/rules" in p.relative_to(root).as_posix()
                      ):
                          errors.append(f"{p.relative_to(root)}: forbidden tracking or stray agent-rule file")
                  agents_md = root / "AGENTS.md"
                  if agents_md.is_file() and agents_md.stat().st_size > 512:
                      errors.append(f"AGENTS.md: {agents_md.stat().st_size}B exceeds 512B budget (encode rules in flake.nix checks instead)")

                  # 2. Every scenario folder under modules/ must be registered in overview data.nix & i18n.
                  scenarios = sorted(p.name for p in (root / "modules").iterdir() if p.is_dir())
                  data_nix = (root / "pkgs" / "overview" / "data.nix").read_text()
                  order_m = re.search(r'sectionOrder\s*=\s*\[([^\]]*)\]', data_nix, re.S)
                  order_ids = set(re.findall(r'"([^"]+)"', order_m.group(1))) if order_m else set()
                  labels_m = re.search(r'sectionLabels\s*=\s*\{([^}]*)\}', data_nix, re.S)
                  label_ids = set(re.findall(r'^\s*([a-zA-Z0-9_-]+)\s*=', labels_m.group(1), re.M)) if labels_m else set()
                  en_sections = set(json.loads((root / "pkgs" / "overview" / "i18n" / "en.json").read_text()).get("sections", {}).keys())
                  for s in scenarios:
                      if s not in order_ids:
                          errors.append(f"pkgs/overview/data.nix: sectionOrder missing scenario '{s}'")
                      if s not in label_ids:
                          errors.append(f"pkgs/overview/data.nix: sectionLabels missing scenario '{s}'")
                      if s not in en_sections:
                          errors.append(f"pkgs/overview/i18n/en.json: sections missing scenario '{s}'")

                  # 3. No hardcoded /home/<username> paths in modules/**/*.nix (use homeDirectory / repoRoot).
                  home_literal = f"/home/{username}"
                  for p in sorted((root / "modules").rglob("*.nix")):
                      for i, line in enumerate(p.read_text().splitlines(), 1):
                          if home_literal in line:
                              errors.append(f"{p.relative_to(root)}:{i}: hardcoded '{home_literal}' (use homeDirectory or repoRoot)")

                  # 4. No empty maintainers lists in pkgs/*.nix.
                  empty_maint_re = re.compile(r'^\s*maintainers\s*=\s*(?:with\s+lib\.maintainers;\s*)?\[\s*\];')
                  for p in sorted((root / "pkgs").glob("*.nix")):
                      for i, line in enumerate(p.read_text().splitlines(), 1):
                          if empty_maint_re.search(line):
                              errors.append(f"{p.relative_to(root)}:{i}: omit empty meta.maintainers")

                  # 5. Non-interactive flags for file/remote commands in repo shell scripts & justfile.
                  cmd_re = re.compile(r'(?:^|[;&|]\s*|\$\(\s*|trap\s+[\'"]\s*)\b(cp|mv|rm|ssh|scp)\b([^;&|)\'"]*)')
                  force_flag_re = re.compile(r'(?:^|\s)-[a-zA-Z]*f')
                  script_files = (
                      sorted((root / "scripts").rglob("*.sh"))
                      + sorted((root / "modules").rglob("*.sh"))
                      + [root / "justfile"]
                  )
                  for p in script_files:
                      for i, line in enumerate(p.read_text().splitlines(), 1):
                          stripped = line.strip()
                          if not stripped or stripped.startswith("#"):
                              continue
                          for m in cmd_re.finditer(stripped):
                              cmd, args = m.group(1), m.group(2)
                              if cmd in ("cp", "mv", "rm") and not force_flag_re.search(args):
                                  errors.append(f"{p.relative_to(root)}:{i}: '{cmd}' must pass -f for non-interactive safety")
                              elif cmd in ("ssh", "scp") and "BatchMode=yes" not in args:
                                  errors.append(f"{p.relative_to(root)}:{i}: '{cmd}' must pass '-o BatchMode=yes'")

                  # 6. Every *.toml file must parse as valid TOML (catches duplicate keys / syntax errors).
                  for p in sorted(root.rglob("*.toml")):
                      try:
                          tomllib.loads(p.read_text())
                      except tomllib.TOMLDecodeError as exc:
                          errors.append(f"{p.relative_to(root)}: invalid TOML: {exc}")

                  if errors:
                      print("Repo hygiene check failed:", file=sys.stderr)
                      for e in errors:
                          print(f"  {e}", file=sys.stderr)
                      sys.exit(1)
                  PY
                  touch $out
                ''
            );

          overview = pkgs.overview;
          fcitx5-hymt-translate = pkgs.fcitx5-hymt-translate;
        };

      formatter.${system} = nixpkgs.legacyPackages.${system}.nixfmt-tree;
    };
}

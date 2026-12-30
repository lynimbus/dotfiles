{
  description = "lynimbus's nixos flake configuration";

  inputs = {
    nixpkgs.url = "github:nixos/nixpkgs/nixos-unstable";
    nixpkgs-stable.url = "github:nixos/nixpkgs/nixos-26.11";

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

    alma-nix = {
      url = "github:lynimbus/alma.nix";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    agent-memory = {
      url = "github:lynimbus/agent-memory";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    obelisk = {
      url = "github:tommy0103/obelisk";
      inputs.nixpkgs.follows = "nixpkgs";
    };

    freesmlauncher = {
      url = "github:FreesmTeam/FreesmLauncher/develop";
      inputs.nixpkgs.follows = "nixpkgs";
    };
  };

  outputs =
    inputs@{
      self,
      nixpkgs,
      nixpkgs-stable,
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

      # Single instantiated nixpkgs package set shared across packages,
      # legacyPackages (fast per-package eval and nix-update), checks,
      # formatter, and the NixOS module fixpoint via nixpkgs.pkgs.
      nixpkgsConfig = {
        allowUnfree = true;
      };

      overlays = [
        local.overlay
        inputs.magpie-releases.overlays.default
        inputs.pi.overlays.default
        inputs.alma-nix.overlays.default
        inputs.freesmlauncher.overlays.default
      ];

      pkgs = import nixpkgs {
        inherit system overlays;
        config = nixpkgsConfig;
      };

      pkgsStable = import nixpkgs-stable {
        inherit system;
        config = nixpkgsConfig;
      };

      # One set of arguments for NixOS and Home Manager modules, so a value
      # reaches whichever module needs it without a second list to maintain.
      moduleArgs = {
        inherit
          inputs
          pkgsStable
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
        # Per package, the nix-update flags and metadata scripts/bump-packages.sh
        # needs (flags, version, buildId, repo-relative file), or null for a
        # package that does not track a release of its own. Adding a package
        # therefore never means editing the script.
        bumpMatrix =
          let
            selfPrefix = "${toString self}/";
            relFile =
              pos:
              if pos != null && nixpkgs.lib.hasPrefix selfPrefix pos then
                let
                  rel = nixpkgs.lib.removePrefix selfPrefix pos;
                  m = builtins.match "(.*):[0-9]+" rel;
                in
                if m != null then builtins.head m else rel
              else
                null;
          in
          builtins.listToAttrs (
            map (
              name:
              let
                drv = pkgs.${name};
                flags = drv.passthru.bump or null;
              in
              {
                inherit name;
                value =
                  if flags == null then
                    null
                  else
                    {
                      inherit flags;
                      version = drv.version or null;
                      buildId = drv.passthru.buildId or null;
                      file = relFile (drv.meta.position or null);
                    };
              }
            ) local.names
          );
      };

      nixosConfigurations.${hostname} = nixpkgs.lib.nixosSystem {
        specialArgs = moduleArgs;
        modules = [
          {
            nixpkgs.pkgs = pkgs;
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

      devShells.${system}.default = pkgs.mkShell {
        packages = with pkgs; [
          nixfmt
          nixfmt-tree
          deadnix
          shellcheck
          go
          clang-tools
          yamllint
          just
        ];

        shellHook = ''
          if command -v git >/dev/null 2>&1 && git rev-parse --is-inside-work-tree >/dev/null 2>&1; then
            repo_root="$(git rev-parse --show-toplevel 2>/dev/null || true)"
            git_common_dir="$(git rev-parse --git-common-dir 2>/dev/null || true)"
            if [ -n "$repo_root" ] && [ -d "$repo_root/.githooks" ] && [ -n "$git_common_dir" ] && [ -w "$git_common_dir" ]; then
              if [ "$(git config --local --get core.hooksPath 2>/dev/null || true)" != ".githooks" ]; then
                git config --local core.hooksPath .githooks 2>/dev/null || true
              fi
            fi
          fi
        '';
      };

      checks.${system} = import ./checks {
        inherit
          self
          inputs
          pkgs
          system
          hostname
          username
          ;
        lib = nixpkgs.lib;
      };

      formatter.${system} = pkgs.nixfmt-tree;
    };
}

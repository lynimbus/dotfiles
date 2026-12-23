{
  inputs,
  lib,
  repoRoot,
  ...
}:

{
  nix.channel.enable = false;
  nix.registry.nixpkgs.flake = inputs.nixpkgs;

  programs.nh = {
    enable = true;
    flake = repoRoot;
  };

  nix.settings = {
    experimental-features = [
      "nix-command"
      "flakes"
    ];
    substituters = lib.mkForce [
      "https://mirrors.ustc.edu.cn/nix-channels/store"
      "https://mirrors.tuna.tsinghua.edu.cn/nix-channels/store"
      "https://cache.nixos.org"
      "https://rxda-cache.cachix.org"
      "https://cache.numtide.com"
      "https://noctalia.cachix.org"
      "https://umbriel.cachix.org"
      # modules/core/boot.nix takes its kernel from xddxdd/nix-cachyos-kernel,
      # whose Hydra pushes the compiled kernels here. Without this entry the LTO
      # kernel is a multi-hour local build.
      "https://cache.lantian.pub/lantian"
    ];
    trusted-public-keys = [
      "cache.nixos.org-1:6NCHdD59X431o0gWypbMrAURkbJ16ZPMQFGspcDShjY="
      "rxda-cache.cachix.org-1:LDGrYaB+dF7wh+uWMLjh5VsckzFnnCyGkMH1sKHN++g="
      "niks3.numtide.com-1:DTx8wZduET09hRmMtKdQDxNNthLQETkc/yaX7M4qK0g="
      "noctalia.cachix.org-1:pCOR47nnMEo5thcxNDtzWpOxNFQsBRglJzxWPp3dkU4="
      "umbriel.cachix.org-1:JfNq/2yg2S6D6z4Z2dVSZrZlDPQTKtexB6GAVLD98nw="
      "lantian:WVGO7vsRMSEN+h7Lp7kv6SAmrkEXgUGbbXm7jMDjBuQ="
    ];
    trusted-users = [
      "root"
      "@wheel"
    ];
    connect-timeout = 5;
    stalled-download-timeout = 30;
    http-connections = 50;
    max-substitution-jobs = 32;
    fallback = true;
    download-buffer-size = 524288000;
    warn-dirty = false;

    # Reclaim store space automatically before a build can fill the 196G root partition.
    min-free = 10737418240;
    max-free = 21474836480;

    # This machine has 16 threads and 22G of memory. Letting Nix run every job
    # with every core oversubscribes both and makes a large build swap, so cap
    # the product at the thread count: 2 jobs of 8 cores each gives a single
    # heavy Rust/C++ build half the machine's threads instead of stalling at 2.
    max-jobs = 2;
    cores = 8;
  };

  # The daemon lowers its own scheduling class so a build cannot starve the
  # session you are typing in. "batch" over "idle" keeps rebuilds from being
  # starved in turn, which matters because a rebuild is how the system gets
  # fixed.
  nix.daemonCPUSchedPolicy = "batch";
  nix.daemonIOSchedClass = "best-effort";
  nix.daemonIOSchedPriority = 6;

  # Deduplicate the store on a nightly schedule rather than enabling
  # auto-optimise-store, avoiding hardlink overhead on every build and download.
  nix.optimise = {
    automatic = true;
    dates = [ "03:45" ];
  };

  nix.gc = {
    automatic = true;
    dates = "weekly";
    persistent = true;
    options = "--delete-older-than 3d";
  };
}

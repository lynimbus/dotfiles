{ inputs, ... }:

{
  imports = [
    inputs.nixos-hardware.nixosModules.mechrevo-gm5hg0a
  ];

  hardware.bluetooth.enable = true;
  services.libinput.enable = true;

  # Allow the RTX 4060 Laptop dGPU to enter RTD3 (D3cold) when idle instead of
  # staying powered on at ~57°C, and preserve VRAM across suspend/resume.
  hardware.nvidia.powerManagement = {
    enable = true;
    finegrained = true;
  };

  zramSwap.enable = true;

  # Let systemd-oomd shed a single runaway user unit before memory pressure
  # freezes the desktop.
  systemd.oomd.enableUserSlices = true;

  # Cap dirty writeback so heavy file copies and extractions flush smoothly
  # instead of buffering gigabytes in RAM and causing I/O stutters, and tune
  # swap behavior for zram-only memory (no disk swap, zero seek latency).
  boot.kernel.sysctl = {
    "vm.dirty_background_bytes" = 67108864;
    "vm.dirty_bytes" = 268435456;
    "vm.swappiness" = 180;
    "vm.page-cluster" = 0;
  };

  services.fstrim.enable = true;

  # Skip access-time writes on the NVMe root partition (matching /mnt/data).
  fileSystems."/".options = [ "noatime" ];

  fileSystems."/mnt/windows" = {
    device = "/dev/disk/by-uuid/24224C5D224C3658";
    fsType = "ntfs3";
    options = [
      "ro"
      "uid=1000"
      "gid=100"
      "windows_names"
      "nofail"
      "x-systemd.automount"
      "x-systemd.idle-timeout=60"
    ];
  };

  fileSystems."/mnt/data" = {
    device = "/dev/disk/by-uuid/fa95be55-f27f-4806-b109-8616fbdffcb3";
    fsType = "btrfs";
    options = [
      "compress=zstd:3"
      "noatime"
      "nofail"
    ];
  };

  services.tuned = {
    enable = true;
    settings.dynamic_tuning = true;
    ppdSettings.main.battery_detection = true;
  };

  services.scx-loader = {
    enable = true;
    config.default_sched = "scx_lavd";
  };

  powerManagement.resumeCommands = ''
    echo -n "serio0" > /sys/bus/serio/drivers/atkbd/unbind 2>/dev/null || true
    echo -n "serio0" > /sys/bus/serio/drivers/atkbd/bind   2>/dev/null || true
  '';
}

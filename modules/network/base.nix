{
  hostname,
  pkgs,
  username,
  ...
}:

{
  networking.hostName = hostname;
  networking.networkmanager.enable = true;

  networking.networkmanager.settings.keyfile.path =
    "/var/lib/nixos/networkmanager/system-connections";

  networking.resolvconf.enable = false;
  environment.etc."resolv.conf".source = "/run/NetworkManager/resolv.conf";

  networking.wireless.scanOnLowSignal = false;

  # Do not stall multi-user.target waiting for Wi-Fi DHCP; sing-box tracks
  # interface and route changes dynamically.
  systemd.services.NetworkManager-wait-online.enable = false;

  boot.kernelModules = [ "tcp_bbr" ];
  boot.kernel.sysctl = {
    "net.core.default_qdisc" = "fq";
    "net.ipv4.tcp_congestion_control" = "bbr";
    "net.core.rmem_max" = 16777216;
    "net.core.wmem_max" = 16777216;
    "net.ipv4.tcp_rmem" = "4096 87380 16777216";
    "net.ipv4.tcp_wmem" = "4096 16384 16777216";
    "net.ipv4.tcp_fastopen" = 3;
    "net.ipv4.tcp_mtu_probing" = 1;
  };

  home-manager.users.${username}.home.packages = [ pkgs.dig ];
}

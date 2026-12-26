{ pkgs, username, ... }:

{
  # Ensure the TUN/TAP kernel module is loaded (CONFIG_TUN=m on CachyOS kernels)
  # so radmin-vpn-linux can create the radminvpn0 TAP device.
  boot.kernelModules = [ "tun" ];

  # Keep NetworkManager from managing or re-configuring the radminvpn0 TAP
  # adapter, which otherwise triggers NDIS adapter-removal crashes inside Wine.
  networking.networkmanager.unmanaged = [ "interface-name:radminvpn0" ];

  # Allow inbound LAN/peer traffic on the Radmin VPN TAP interface declaratively.
  networking.firewall.trustedInterfaces = [ "radminvpn0" ];

  home-manager.users.${username} = {
    home.packages = [ pkgs.radmin-vpn-linux ];
  };
}

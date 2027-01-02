{ pkgs, username, ... }:

{
  # Ensure the TUN/TAP kernel module is loaded (CONFIG_TUN=m on CachyOS kernels)
  # so radmin-vpn-linux can create the radminvpn0 TAP device.
  boot.kernelModules = [ "tun" ];

  # Keep NetworkManager from managing or re-configuring the radminvpn0 TAP
  # adapter, which otherwise triggers NDIS adapter-removal crashes inside Wine.
  networking.networkmanager.unmanaged = [ "interface-name:radminvpn0" ];

  # Default-deny inbound traffic on radminvpn0; outbound peer connections work
  # via NixOS's stateful ESTABLISHED,RELATED rule. Add specific ports here only
  # when hosting a LAN game or service over Radmin VPN.
  networking.firewall.interfaces."radminvpn0" = {
    allowedTCPPorts = [ ];
    allowedUDPPorts = [ ];
  };

  home-manager.users.${username} = {
    home.packages = [ pkgs.radmin-vpn-linux ];
  };
}

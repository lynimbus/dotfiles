{ pkgs, username, ... }:

let
  dockerBridgeInterface = "docker0";
  dockerBridgeSubnet = "172.17.0.0/16";
  singBoxBypassMark = "0x2024/0x2027";
  proxyPort = 7890;
in
{
  # Rootful Docker is required because Blackhole maps the project UID to the container user (rootless maps to UID 0).
  virtualisation.docker = {
    enable = true;
    enableOnBoot = false;
  };

  # Allow sing-box to bind docker0's proxy address at boot before on-demand dockerd creates the bridge.
  boot.kernel.sysctl."net.ipv4.ip_nonlocal_bind" = 1;

  users.users.${username}.extraGroups = [ "docker" ];

  # Bypass sing-box TUN for Docker egress using sing-box's prematch mark (verify via `nft list chain inet sing-box prerouting_prematch`).
  networking.firewall.extraCommands = ''
    iptables -t mangle -C PREROUTING -s ${dockerBridgeSubnet} -j MARK --set-xmark ${singBoxBypassMark} 2>/dev/null \
      || iptables -t mangle -A PREROUTING -s ${dockerBridgeSubnet} -j MARK --set-xmark ${singBoxBypassMark}
  '';

  # Keep the proxy port reachable from containers on docker0 without exposing it on other interfaces.
  networking.firewall.interfaces.${dockerBridgeInterface}.allowedTCPPorts = [ proxyPort ];

  home-manager.users.${username} = {
    home.packages = [ pkgs.blackhole ];

    home.sessionVariables.BLACKHOLE_PROXY = "http://host.docker.internal:${toString proxyPort}";
  };
}

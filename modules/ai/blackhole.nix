{ pkgs, username, ... }:

{
  # Blackhole runs Claude Code in a container that mounts only the project it
  # was started in. It needs a rootful engine: its entrypoint maps the project's
  # UID onto the container's node user, and it refuses a rootless daemon because
  # that maps the files to UID 0 instead.
  virtualisation.docker = {
    enable = true;
    # Leave docker.socket listening and start dockerd on first use instead of
    # holding up boot.
    enableOnBoot = false;
  };

  # sing-box binds its blackhole proxy inbound to docker0's 172.17.0.1:7890
  # during boot, before dockerd has created the bridge. Allowing nonlocal binds
  # prevents a bind failure and 10s restart loop while keeping docker on-demand.
  boot.kernel.sysctl."net.ipv4.ip_nonlocal_bind" = 1;

  # The module creates the docker group and puts nobody in it. Without the
  # membership the socket is only reachable through sudo, which the launcher
  # rejects just as firmly as rootless: sudo would hand the project to root.
  users.users.${username}.extraGroups = [ "docker" ];

  # sing-box's TUN intercepts forwarded Docker traffic and every container
  # connection dies at the first SYN, so image builds (apt, npm) hang and a
  # session that is not on the proxy has no network at all. Marking traffic
  # arriving on docker0 from the bridge subnet with the mark the interception
  # already honours lets those packets take the plain route instead; the
  # containers then reach the internet, and 172.17.0.1 stays reachable from
  # them, which is what the proxy below needs. Scoping to `-i docker0` prevents
  # peers on other interfaces from spoofing 172.17.0.0/16 to obtain the bypass
  # mark. 0x2024 is sing-box's own constant: `nft list chain inet sing-box
  # prerouting_prematch` shows it on the rule that returns early. If container
  # egress breaks after a sing-box upgrade, that is the line to re-read.
  networking.firewall.extraCommands = ''
    while iptables -t mangle -D PREROUTING -s 172.17.0.0/16 -j MARK --set-xmark 0x2024/0x2027 2>/dev/null; do :; done
    iptables -t mangle -C PREROUTING -i docker0 -s 172.17.0.0/16 -j MARK --set-xmark 0x2024/0x2027 2>/dev/null \
      || iptables -t mangle -A PREROUTING -i docker0 -s 172.17.0.0/16 -j MARK --set-xmark 0x2024/0x2027
  '';

  networking.firewall.extraStopCommands = ''
    iptables -t mangle -D PREROUTING -i docker0 -s 172.17.0.0/16 -j MARK --set-xmark 0x2024/0x2027 2>/dev/null || true
    iptables -t mangle -D PREROUTING -s 172.17.0.0/16 -j MARK --set-xmark 0x2024/0x2027 2>/dev/null || true
  '';

  # The other direction: sessions go through sing-box's mixed inbound on the
  # bridge gateway (BLACKHOLE_PROXY below points at it), and the daemon would
  # drop that packet at INPUT. Scoping the rule to docker0 keeps 7890 shut on
  # the wireless interface.
  networking.firewall.interfaces."docker0".allowedTCPPorts = [ 7890 ];

  home-manager.users.${username} = {
    # The package supplies both names, `blackhole` and `claude`.
    home.packages = [ pkgs.blackhole ];

    # Blackhole's Docker backend can only reach the internet through one HTTP
    # proxy: it builds an internal-only network whose single relay dials this
    # address, and a session that cannot reach it fails closed instead of falling
    # back to direct access.
    home.sessionVariables.BLACKHOLE_PROXY = "http://host.docker.internal:7890";
  };
}

{
  pkgs,
  username,
  homeDirectory,
  sshPublicKey,
  ...
}:

{
  users.users.${username} = {
    isNormalUser = true;
    description = username;
    home = homeDirectory;
    hashedPasswordFile = "/var/lib/nixos/user-password-hash";
    openssh.authorizedKeys.keys = [
      sshPublicKey
    ];
    extraGroups = [
      "networkmanager"
      "wheel"
    ];
    shell = pkgs.fish;
  };

  programs.fish.enable = true;

  security.sudo.wheelNeedsPassword = false;
}

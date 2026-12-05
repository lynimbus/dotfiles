{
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
  };

  security.sudo.wheelNeedsPassword = false;
}

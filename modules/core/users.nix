{
  username,
  homeDirectory,
  ...
}:

{
  users.users.${username} = {
    isNormalUser = true;
    description = username;
    home = homeDirectory;
    hashedPasswordFile = "/var/lib/nixos/user-password-hash";
    extraGroups = [
      "networkmanager"
      "wheel"
    ];
  };

  security.sudo.wheelNeedsPassword = false;
}

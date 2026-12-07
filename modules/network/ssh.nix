{ sshKey, username, ... }:

{
  home-manager.users.${username} = {
    services.ssh-agent.enable = true;

    programs.ssh = {
      enable = true;
      enableDefaultConfig = false;
      settings = {
        "*" = {
          addKeysToAgent = "yes";
          KexAlgorithms = [
            "mlkem768x25519-sha256"
            "sntrup761x25519-sha512"
          ];
        };
        "github.com" = {
          hostname = "github.com";
          user = "git";
          identityFile = sshKey;
        };
      };
    };
  };
}

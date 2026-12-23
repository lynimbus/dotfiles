{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    # Keep nix-init and nix-update on PATH for scripts/{scaffold,bump}-package*.sh.
    home.packages = with pkgs; [
      nix-init
      nix-update
      nixfmt
      nixd
      nvd
    ];

    xdg.configFile."nix-init/config.toml".text = ''
      nixpkgs = '${pkgs.path}'

      # Prevent nix-init from auto-committing in this jj-managed repo.
      commit = false

      # Pass "-" so nixfmt reads stdin explicitly without warning.
      [format]
      command = ["nixfmt", "-"]

      # Reuse gh's keyring token to avoid GitHub's 60/hr anonymous API limit.
      [access-tokens]
      "github.com".command = ["gh", "auth", "token"]
    '';
  };
}

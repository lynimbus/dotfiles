{
  email,
  pkgs,
  sshKey,
  sshPublicKey,
  username,
  ...
}:

{
  home-manager.users.${username} = {
    home.packages = [ pkgs.gh ];

    programs.git = {
      enable = true;
      ignores = [
        "result"
        "result-*"
        ".direnv/"
        "*.swp"
        ".DS_Store"
      ];
      signing = {
        format = "ssh";
        key = sshKey;
        signByDefault = true;
        allowedSigners = "${email} ${sshPublicKey}";
      };
      settings = {
        user.name = username;
        user.email = email;
        init.defaultBranch = "main";
        pull.rebase = true;
        merge.conflictstyle = "zdiff3";
        diff.colorMoved = "default";
        push.autoSetupRemote = true;
        fetch.prune = true;
        rerere.enabled = true;
      };
    };

    programs.delta = {
      enable = true;
      enableGitIntegration = true;
      options = {
        navigate = true;
        line-numbers = true;
        dark = true;
      };
    };
  };
}

{ pkgs, username, ... }:

{
  home-manager.users.${username} = {
    home.packages = [ pkgs.mayoi ];

    programs.helix = {
      enable = true;
      defaultEditor = true;

      extraPackages = with pkgs; [
        gopls
        typescript-language-server
        vscode-langservers-extracted
        clang-tools
        zls
        ruff
        basedpyright
        bash-language-server
        taplo
        yaml-language-server
        marksman
      ];

      settings = {
        editor = {
          line-number = "relative";
          cursorline = true;
          bufferline = "multiple";
          color-modes = true;
          true-color = true;
          cursor-shape = {
            insert = "bar";
            normal = "block";
            select = "underline";
          };
          lsp = {
            display-inlay-hints = true;
            display-messages = true;
          };
          indent-guides = {
            render = true;
            character = "┆";
          };
        };
      };

      languages = {
        language = [
          {
            name = "nix";
            auto-format = true;
            formatter.command = "nixfmt";
            language-servers = [ "nixd" ];
          }
        ];
      };
    };
  };
}

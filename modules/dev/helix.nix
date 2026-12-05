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
          scrolloff = 5;
          bufferline = "multiple";
          color-modes = true;
          true-color = true;
          end-of-line-diagnostics = "hint";
          inline-diagnostics.cursor-line = "warning";
          soft-wrap.enable = true;
          file-picker.hidden = false;
          auto-save = {
            focus-lost = true;
            after-delay = {
              enable = true;
              timeout = 3000;
            };
          };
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
          statusline = {
            left = [
              "mode"
              "spinner"
              "file-name"
              "file-modification-indicator"
            ];
            right = [
              "diagnostics"
              "selections"
              "position"
              "file-encoding"
              "file-type"
            ];
          };
        };

        keys.normal = {
          C-s = ":w";
          esc = [
            "collapse_selection"
            "keep_primary_selection"
          ];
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

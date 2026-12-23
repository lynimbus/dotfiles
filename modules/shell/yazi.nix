{
  lib,
  pkgs,
  username,
  ...
}:

let
  mediainfoRules = [
    {
      mime = "{audio,video,image}/*";
      run = "mediainfo";
    }
    {
      mime = "application/{subrip,postscript,illustrator,dvb.ait,vnd.adobe.illustrator,eps}";
      run = "mediainfo";
    }
    {
      url = "*.{ai,eps,ait}";
      run = "mediainfo";
    }
  ];

  key =
    on: run: desc:
    let
      chord = lib.splitString " " on;
    in
    {
      on = if builtins.length chord == 1 then on else chord;
      inherit run desc;
    };
in
{
  home-manager.users.${username} = {
    programs.yazi = {
      enable = true;
      enableFishIntegration = true;
      shellWrapperName = "y";

      extraPackages = with pkgs; [
        ouch
        unar
        unrar
        mediainfo
        glow
        ripdrag
        trash-cli
        nushell
      ];

      plugins = with pkgs.yaziPlugins; {
        inherit
          compress
          ouch
          smart-enter
          chmod
          mount
          git
          mediainfo
          piper
          diff
          drag
          sudo
          ;
      };

      initLua = ''
        require("git"):setup { order = 1500 }
        require("restore"):setup {
          show_confirm = true,
          suppress_success_notification = false,
        }
      '';

      settings = {
        mgr = {
          ratio = [
            1
            3
            4
          ];
          sort_by = "alphabetical";
          sort_sensitive = false;
          sort_dir_first = true;
          linemode = "size";
          show_symlink = true;
        };
        preview = {
          wrap = "yes";
        };
        opener = {
          extract = [
            {
              run = "ya pub extract --list %s";
              desc = "Extract here";
            }
            {
              run = "unar %s";
              desc = "Extract with unar (CJK encoding)";
              for = "unix";
            }
            {
              run = "ouch d -y %s";
              desc = "Extract with ouch";
              for = "unix";
            }
          ];
        };
        plugin = {
          prepend_fetchers = [
            {
              url = "*";
              run = "git";
              group = "git";
            }
            {
              url = "*/";
              run = "git";
              group = "git";
            }
          ];
          prepend_preloaders = mediainfoRules;
          prepend_previewers = [
            {
              mime = "application/{*zip,tar,bzip2,7z*,rar,xz,zstd,java-archive}";
              run = "ouch --show-file-icons";
            }
          ]
          ++ mediainfoRules
          ++ [
            {
              url = "*.md";
              run = ''piper -- CLICOLOR_FORCE=1 glow -w=$w -s=dark "$1"'';
            }
          ];
        };
      };

      keymap = {
        mgr.prepend_keymap = [
          # Navigation and file utilities
          (key "l" "plugin smart-enter" "Enter the child directory, or open the file")
          (key "c m" "plugin chmod" "Chmod on selected files")
          (key "M" "plugin mount" "Open mount manager")
          (key "u" "plugin restore" "Restore last trashed files/folders")
          (key "U" "plugin restore -- --interactive" "Restore trashed files/folders interactively")
          (key "=" "plugin diff" "Diff selected file with hovered file")
          (key "<C-g>" "plugin drag" "Drag selected files with ripdrag")

          # Archives
          (key "C" "plugin ouch" "Compress selected files with ouch")
          (key "c a a" "plugin compress" "Archive selected files")
          (key "c a p" "plugin compress -p" "Archive selected files (password)")
          (key "c a h" "plugin compress -ph" "Archive selected files (password + header)")
          (key "c a l" "plugin compress -l" "Archive selected files (compression level)")
          (key "c a u" "plugin compress -phl" "Archive selected files (password + header + level)")

          # Media preview toggles
          (key "<F3>" "plugin mediainfo -- toggle-metadata" "Toggle media preview metadata")
          (key "<F4>" "plugin mediainfo -- toggle-preview" "Toggle media preview image")

          # Sudo operations
          (key "R p p" "plugin sudo -- paste" "Sudo paste")
          (key "R P" "plugin sudo -- paste --force" "Sudo paste (overwrite)")
          (key "R r" "plugin sudo -- rename" "Sudo rename/bulk-rename")
          (key "R p l" "plugin sudo -- link" "Sudo symlink (absolute)")
          (key "R p r" "plugin sudo -- link --relative" "Sudo symlink (relative)")
          (key "R p L" "plugin sudo -- hardlink" "Sudo hardlink")
          (key "R a" "plugin sudo -- create" "Sudo create")
          (key "R d" "plugin sudo -- remove" "Sudo trash")
          (key "R D" "plugin sudo -- remove --permanently" "Sudo delete permanently")
          (key "R m" "plugin sudo -- chmod" "Sudo chmod")
        ];
      };
    };
  };
}

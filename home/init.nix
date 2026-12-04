{
  config,
  lib,
  repoRoot,
  ...
}:

{
  # Shared out-of-store symlink helper for desktop configs kept editable without
  # rebuilding, passed to every Home Manager module without relative imports.
  _module.args.liveFiles =
    {
      from,
      into,
      files,
    }:
    builtins.listToAttrs (
      map (
        file:
        let
          relPath = "${from}/${file}";
          repoPath = ./. + "/${relPath}";
        in
        assert lib.assertMsg (builtins.pathExists repoPath) "liveFiles: missing home/${relPath}";
        {
          name = "${into}/${file}";
          value.source = config.lib.file.mkOutOfStoreSymlink "${repoRoot}/home/${relPath}";
        }
      ) files
    );

  imports = [
    ./core.nix
    ./fonts.nix
    ./packages.nix
    ./mimeapps.nix

    ./programs/fish.nix
    ./programs/git.nix
    ./programs/jujutsu.nix
    ./programs/ssh.nix
    ./programs/direnv.nix
    ./programs/fzf.nix
    ./programs/zoxide.nix
    ./programs/yazi.nix
    ./programs/helix.nix
    ./programs/tmux.nix
    ./programs/ghostty.nix
    ./programs/mpv.nix
    ./programs/obs-studio.nix
    ./programs/lutris.nix
    ./programs/hourly-chime.nix
    ./programs/hy-mt2.nix
    ./programs/memo.nix
    ./programs/pi.nix
    ./programs/magpie.nix
    ./programs/t3code-jj.nix
    ./programs/blackhole.nix
    ./programs/rust.nix
    ./audio/rnnoise.nix

    ./desktop/keyboard-backlight.nix
    ./desktop/umbriel/default.nix
    ./desktop/noctalia/default.nix
    ./desktop/luciole/default.nix
    ./desktop/fcitx5/default.nix
  ];
}

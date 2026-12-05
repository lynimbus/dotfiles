{ repoRoot, username, ... }:

{
  # Shared out-of-store symlink helper for configs kept editable without
  # rebuilding, passed to every Home Manager module without relative imports.
  home-manager.users.${username} =
    { config, lib, ... }:
    {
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
            assert lib.assertMsg (builtins.pathExists repoPath) "liveFiles: missing modules/${relPath}";
            {
              name = "${into}/${file}";
              value.source = config.lib.file.mkOutOfStoreSymlink "${repoRoot}/modules/${relPath}";
            }
          ) files
        );
    };

  imports = [
    ./core
    ./desktop
    ./shell
    ./dev
    ./ai
    ./network
    ./gaming
    ./media
  ];
}

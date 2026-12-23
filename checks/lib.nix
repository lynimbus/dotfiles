{
  self,
  pkgs,
  lib,
}:

{
  mkFailureCheck =
    name: sections:
    let
      firstFailed = lib.findFirst (section: section.failures != [ ]) null sections;
    in
    pkgs.runCommandLocal name { } (
      if firstFailed == null then
        "touch $out"
      else
        let
          indent = firstFailed.indent or "";
          formattedLines = map (failure: "${indent}${failure}") firstFailed.failures;
        in
        ''
          cat >&2 <<'EOF'
          ${firstFailed.header}
          ${lib.concatStringsSep "\n" formattedLines}
          EOF
          exit 1
        ''
    );

  nixFilesUnder =
    dir:
    map toString (
      builtins.filter (path: lib.hasSuffix ".nix" (toString path)) (lib.filesystem.listFilesRecursive dir)
    );

  stripSelf = path: lib.removePrefix "${toString self}/" (toString path);

  readLines = path: map (lib.removeSuffix "\r") (lib.splitString "\n" (builtins.readFile path));
}

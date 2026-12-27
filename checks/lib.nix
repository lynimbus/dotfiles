{
  self,
  pkgs,
  lib,
}:

{
  mkFailureCheck =
    name: sections:
    let
      failedSections = builtins.filter (section: section.failures != [ ]) sections;
      formatSection =
        section:
        let
          indent = section.indent or "";
          formattedLines = map (failure: "${indent}${failure}") section.failures;
        in
        lib.concatStringsSep "\n" ([ section.header ] ++ formattedLines);
    in
    pkgs.runCommandLocal name { } (
      if failedSections == [ ] then
        "touch $out"
      else
        ''
          cat >&2 <<'EOF'
          ${lib.concatStringsSep "\n\n" (map formatSection failedSections)}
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

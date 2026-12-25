{
  self,
  inputs,
  lib,
  helpers,
}:

let
  expected = import (self + "/pkgs/overview/mk-data.nix") {
    inherit self inputs;
    includeIcons = false;
  };

  stripIcons =
    data:
    data
    // {
      sections = map (
        section:
        section
        // {
          items = map (item: item // { icon = null; }) (section.items or [ ]);
        }
      ) (data.sections or [ ]);
    };

  actual = stripIcons (builtins.fromJSON (builtins.readFile (self + "/pkgs/overview/snapshot.json")));

  allKeys = lib.unique (builtins.attrNames expected ++ builtins.attrNames actual);

  mismatchedKeys = builtins.filter (
    key: !(actual ? ${key}) || !(expected ? ${key}) || actual.${key} != expected.${key}
  ) allKeys;

  failures = map (key: "mismatched key: ${key}") mismatchedKeys;
in
helpers.mkFailureCheck "check-overview-snapshot" [
  {
    header = "pkgs/overview/snapshot.json is out of date with the flake (run `just snapshot` to refresh):";
    indent = "  ";
    inherit failures;
  }
]

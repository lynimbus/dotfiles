{
  self,
  lib,
  username,
  helpers,
  moduleWiring,
}:

let
  modulesDir = self + "/modules";
  allRepoFiles = lib.filesystem.listFilesRecursive self;

  # 1. No markdown TODO / MEMORY drift files or stray agent rule files, and cap AGENTS.md size.
  forbiddenNames = [
    "todo.md"
    "tasks.md"
    "memory.md"
    "claude.md"
    ".cursorrules"
  ];
  forbiddenFileFailures = builtins.concatMap (
    filePath:
    let
      relativePath = helpers.stripSelf filePath;
      fileName = lib.toLower (builtins.baseNameOf relativePath);
    in
    lib.optional (
      builtins.elem fileName forbiddenNames || lib.hasInfix ".cursor/rules" relativePath
    ) "${relativePath}: forbidden tracking or stray agent-rule file"
  ) allRepoFiles;

  agentsMdType = (builtins.readDir self)."AGENTS.md" or null;
  agentsMdSize =
    if agentsMdType == "regular" || agentsMdType == "symlink" then
      builtins.stringLength (builtins.readFile (self + "/AGENTS.md"))
    else
      0;
  agentsMdFailures =
    lib.optional (agentsMdSize > 512)
      "AGENTS.md: ${toString agentsMdSize}B exceeds 512B budget (encode rules in flake.nix checks instead)";

  # 2. Every scenario folder under modules/ must be registered in overview sections.nix & i18n.
  scenarios = builtins.attrNames (
    lib.filterAttrs (_: entryType: entryType == "directory") (builtins.readDir modulesDir)
  );
  sections = import (self + "/pkgs/overview/sections.nix");
  orderIds = sections.sectionOrder;
  labelIds = builtins.attrNames sections.sectionLabels;
  enJson = builtins.fromJSON (builtins.readFile (self + "/pkgs/overview/i18n/en.json"));
  enSections =
    if builtins.isAttrs (enJson.sections or null) then builtins.attrNames enJson.sections else [ ];
  scenarioFailures = builtins.concatMap (
    scenario:
    lib.optional (
      !(builtins.elem scenario orderIds)
    ) "pkgs/overview/sections.nix: sectionOrder missing scenario '${scenario}'"
    ++ lib.optional (
      !(builtins.elem scenario labelIds)
    ) "pkgs/overview/sections.nix: sectionLabels missing scenario '${scenario}'"
    ++ lib.optional (
      !(builtins.elem scenario enSections)
    ) "pkgs/overview/i18n/en.json: sections missing scenario '${scenario}'"
  ) scenarios;

  # 3. No hardcoded /home/<username> paths in modules/**/*.nix (use homeDirectory / repoRoot).
  homeLiteral = "/home/${username}";
  moduleNixFiles = helpers.nixFilesUnder modulesDir;
  hardcodedHomeFailures = builtins.concatMap (
    filePath:
    let
      relativePath = helpers.stripSelf filePath;
    in
    builtins.concatLists (
      lib.imap1 (
        lineNumber: line:
        lib.optional (lib.hasInfix homeLiteral line) "${relativePath}:${toString lineNumber}: hardcoded '${homeLiteral}' (use homeDirectory or repoRoot)"
      ) (helpers.readLines filePath)
    )
  ) moduleNixFiles;

  # 4. No empty maintainers lists in pkgs/*.nix.
  pkgsNixFiles = map (name: self + "/pkgs/${name}") (
    builtins.attrNames (
      lib.filterAttrs (name: entryType: entryType == "regular" && lib.hasSuffix ".nix" name) (
        builtins.readDir (self + "/pkgs")
      )
    )
  );
  emptyMaintRe = "[ \t]*maintainers[ \t]*=[ \t]*(with[ \t]+lib\\.maintainers;[ \t]*)?\\[[ \t]*];.*";
  emptyMaintFailures = builtins.concatMap (
    filePath:
    let
      relativePath = helpers.stripSelf filePath;
    in
    builtins.concatLists (
      lib.imap1 (
        lineNumber: line:
        lib.optional (
          builtins.match emptyMaintRe line != null
        ) "${relativePath}:${toString lineNumber}: omit empty meta.maintainers"
      ) (helpers.readLines filePath)
    )
  ) pkgsNixFiles;

  # 5. Every *.toml file must parse as valid TOML (catches duplicate keys / syntax errors),
  # and Noctalia user templates with a post_hook must not set hook_async = false.
  tomlFiles = builtins.filter (filePath: lib.hasSuffix ".toml" (toString filePath)) allRepoFiles;
  tomlValid = builtins.all (
    filePath:
    builtins.addErrorContext "while validating TOML file ${helpers.stripSelf filePath}" (
      builtins.deepSeq (builtins.fromTOML (builtins.readFile filePath)) true
    )
  ) tomlFiles;
  noctaliaConfigPath = self + "/modules/desktop/noctalia/config.toml";
  noctaliaConfig = builtins.fromTOML (builtins.readFile noctaliaConfigPath);
  noctaliaUserTemplates = noctaliaConfig.theme.templates.user or { };
  noctaliaPostHookFailures = builtins.concatMap (
    name:
    let
      entry = noctaliaUserTemplates.${name};
    in
    lib.optional (
      builtins.isAttrs entry && entry ? post_hook && (entry.hook_async or true) == false
    ) "modules/desktop/noctalia/config.toml: ${name} post_hook must not set hook_async = false"
  ) (builtins.attrNames noctaliaUserTemplates);

  # 6. No writeShellScript / writeShellScriptBin in modules/**/*.nix (use pkgs.writeShellApplication).
  inlineScriptFailures = builtins.concatMap (
    filePath:
    let
      relativePath = helpers.stripSelf filePath;
    in
    builtins.concatLists (
      lib.imap1 (
        lineNumber: line:
        lib.optional (lib.hasInfix "writeShellScript" line) "${relativePath}:${toString lineNumber}: use pkgs.writeShellApplication instead of writeShellScript/writeShellScriptBin"
      ) (helpers.readLines filePath)
    )
  ) moduleNixFiles;

  # 7. No inline bash shebang recipes in justfile (extract to scripts/ so shellcheck lints them).
  justfileShebangRe = "[ \t]*#!.*bash.*";
  justfileShebangFailures = builtins.concatLists (
    lib.imap1 (
      lineNumber: line:
      lib.optional (
        builtins.match justfileShebangRe line != null
      ) "justfile:${toString lineNumber}: extract inline bash recipe into scripts/ so shellcheck lints it"
    ) (helpers.readLines (self + "/justfile"))
  );

  # 6. Every *.json file must parse as valid JSON.
  jsonFiles = builtins.filter (filePath: lib.hasSuffix ".json" (toString filePath)) allRepoFiles;
  jsonValid = builtins.all (
    filePath:
    builtins.addErrorContext "while validating JSON file ${helpers.stripSelf filePath}" (
      builtins.deepSeq (builtins.fromJSON (builtins.readFile filePath)) true
    )
  ) jsonFiles;

  hygieneFailures =
    forbiddenFileFailures
    ++ agentsMdFailures
    ++ scenarioFailures
    ++ hardcodedHomeFailures
    ++ emptyMaintFailures
    ++ noctaliaPostHookFailures
    ++ inlineScriptFailures
    ++ justfileShebangFailures;
in
assert moduleWiring.liveFilesForced;
assert tomlValid;
assert jsonValid;
helpers.mkFailureCheck "check-repo-hygiene" [
  {
    header = "Module hygiene check failed:";
    failures = moduleWiring.moduleFailures;
  }
  {
    header = "Repo hygiene check failed:";
    indent = "  ";
    failures = hygieneFailures;
  }
]

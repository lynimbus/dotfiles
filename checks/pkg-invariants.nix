{
  self,
  lib,
  system,
  helpers,
}:

let
  pkgDerivations = self.packages.${system};

  nvfetcherTomlPath = self + "/pkgs/nvfetcher.toml";
  nvfetcherJsonPath = self + "/pkgs/_sources/generated.json";
  nvfetcherConfig =
    if builtins.pathExists nvfetcherTomlPath then
      builtins.fromTOML (builtins.readFile nvfetcherTomlPath)
    else
      { };
  nvfetcherGenerated =
    if builtins.pathExists nvfetcherJsonPath then
      builtins.fromJSON (builtins.readFile nvfetcherJsonPath)
    else
      { };
  nvfetcherNames = builtins.attrNames nvfetcherConfig;

  nvfetcherFailures = builtins.concatMap (
    name:
    let
      drv = pkgDerivations.${name} or null;
      hasBump = drv != null && drv ? passthru && drv.passthru ? bump;
      bump = if hasBump then drv.passthru.bump else null;
    in
    lib.optional (
      !(nvfetcherGenerated ? ${name})
    ) "${name}: declared in pkgs/nvfetcher.toml but missing from pkgs/_sources/generated.json"
    ++ lib.optional (
      drv == null
    ) "${name}: declared in pkgs/nvfetcher.toml but missing pkgs/${name}.nix"
    ++ lib.optional (
      bump != null
    ) "${name}: managed by nvfetcher; set passthru.bump = null so nix-update does not also touch it"
  ) nvfetcherNames;

  invariantFailures = builtins.concatMap (
    name:
    let
      drv = pkgDerivations.${name};
      hasBump = drv ? passthru && drv.passthru ? bump;
      bump = if hasBump then drv.passthru.bump else null;
      bumpValidList = bump == null || (builtins.isList bump && builtins.all builtins.isString bump);
      bumpList = if bump != null && bumpValidList then bump else [ ];
      doInstallCheck = drv.doInstallCheck or false;
      unknownBumpFlags = builtins.filter (lib.hasPrefix "--bump-") bumpList;
      src = drv.src or null;
      isFetchUrl = src != null && (src ? url) && !(src ? rev) && !(src ? tag);
      pos = (drv.meta or { }).position or "";
      srcPos = builtins.unsafeGetAttrPos "src" drv;
      expectedFile = "/pkgs/${name}.nix";
      expectedPos = "${expectedFile}:";
    in
    lib.optional ((drv.pname or drv.name or "") == "") "${name}: missing pname/name"
    ++ lib.optional (
      (drv.version or null) != null && (drv.pname or "") == ""
    ) "${name}: versioned derivation must set pname"
    ++ lib.optional (((drv.meta or { }).description or "") == "") "${name}: missing meta.description"
    ++ lib.optional (!hasBump) "${name}: must set passthru.bump explicitly (list or null)"
    ++ lib.optional (
      hasBump && !bumpValidList
    ) "${name}: passthru.bump must be a list of strings or null"
    ++ lib.optional (
      drv ? passthru && drv.passthru ? updateScript
    ) "${name}: use passthru.bump instead of passthru.updateScript"
    ++ lib.optional (
      unknownBumpFlags != [ ]
    ) "${name}: unknown --bump-* flag(s): ${lib.concatStringsSep ", " unknownBumpFlags}"
    ++ lib.optional (
      bump != null && !(lib.hasInfix expectedPos pos)
    ) "${name}: meta.position (${pos}) must point into pkgs/${name}.nix for nix-update"
    ++ lib.optional (
      bump != null && srcPos != null && !(lib.hasSuffix expectedFile srcPos.file)
    ) "${name}: src position (${srcPos.file}) must point into pkgs/${name}.nix for nix-update"
    ++ lib.optional (
      bump != null && bumpValidList && doInstallCheck && !(builtins.elem "--build" bumpList)
    ) "${name}: package with doInstallCheck = true and passthru.bump must include \"--build\""
    ++ lib.optional (
      bump != null && bumpValidList && isFetchUrl && !doInstallCheck
    ) "${name}: fetchurl package with passthru.bump must enable doInstallCheck = true"
    ++ lib.optional (
      bump != null && bumpValidList && isFetchUrl && !(builtins.elem "--build" bumpList)
    ) "${name}: fetchurl package with passthru.bump must include \"--build\""
  ) (builtins.attrNames pkgDerivations);
in
helpers.mkFailureCheck "check-pkg-invariants" [
  {
    header = "Package invariant check failed:";
    failures = nvfetcherFailures ++ invariantFailures;
  }
]

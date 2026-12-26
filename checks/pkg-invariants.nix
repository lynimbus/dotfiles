{
  self,
  lib,
  system,
  helpers,
}:

let
  pkgDerivations = self.packages.${system};

  knownBumpPrefixes = [
    "--bump-maven="
    "--bump-manifest="
    "--bump-app-manifest="
  ];

  isFetchUrlDrv = d: builtins.isAttrs d && (d ? url) && !(d ? rev) && !(d ? tag);

  customDepAttrs =
    flags:
    let
      len = builtins.length flags;
    in
    builtins.concatLists (
      lib.imap0 (
        i: flag:
        if lib.hasPrefix "--custom-dep=" flag then
          let
            attr = lib.removePrefix "--custom-dep=" flag;
          in
          lib.optional (attr != "") attr
        else if flag == "--custom-dep" && i + 1 < len then
          [ (builtins.elemAt flags (i + 1)) ]
        else
          [ ]
      ) flags
    );

  resolveCustomDep =
    drv: attr:
    let
      path = lib.splitString "." attr;
    in
    lib.attrByPath path (lib.attrByPath path null (drv.passthru or { })) drv;

  invariantFailures = builtins.concatMap (
    name:
    let
      drv = pkgDerivations.${name};
      bump = drv.passthru.bump or null;
      bumpValidList = bump == null || (builtins.isList bump && builtins.all builtins.isString bump);
      bumpList = if bump != null && bumpValidList then bump else [ ];
      unknownBumpFlags = builtins.filter (
        flag:
        lib.hasPrefix "--bump-" flag
        && !(builtins.any (prefix: lib.hasPrefix prefix flag) knownBumpPrefixes)
      ) bumpList;
      hasAppManifest = builtins.any (lib.hasPrefix "--bump-app-manifest=") bumpList;
      isFetchUrl = isFetchUrlDrv (drv.src or null);
      hasFetchUrlCustomDep =
        isFetchUrlDrv (drv.passthru.tarball or null)
        || builtins.any (attr: isFetchUrlDrv (resolveCustomDep drv attr)) (customDepAttrs bumpList);
      hasInstallCheck = (drv.doInstallCheck or false) == true;
      requiresBuild = isFetchUrl || hasFetchUrlCustomDep || hasInstallCheck;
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
    ++ lib.optional (!bumpValidList) "${name}: passthru.bump must be a list of strings or null"
    ++ lib.optional (
      drv ? passthru && drv.passthru ? updateScript
    ) "${name}: use passthru.bump instead of passthru.updateScript"
    ++ lib.optional (
      unknownBumpFlags != [ ]
    ) "${name}: unknown --bump-* flag(s): ${lib.concatStringsSep ", " unknownBumpFlags}"
    ++ lib.optional (
      hasAppManifest && (drv.passthru.buildId or "") == ""
    ) "${name}: --bump-app-manifest requires non-empty passthru.buildId"
    ++ lib.optional (
      bump != null && !(lib.hasInfix expectedPos pos)
    ) "${name}: meta.position (${pos}) must point into pkgs/${name}.nix for nix-update"
    ++ lib.optional (
      bump != null && srcPos != null && !(lib.hasSuffix expectedFile srcPos.file)
    ) "${name}: src position (${srcPos.file}) must point into pkgs/${name}.nix for nix-update"
    ++ lib.optional (
      bump != null && bumpValidList && requiresBuild && !(builtins.elem "--build" bumpList)
    ) "${name}: fetchurl or doInstallCheck package with passthru.bump must include \"--build\""
  ) (builtins.attrNames pkgDerivations);
in
helpers.mkFailureCheck "check-pkg-invariants" [
  {
    header = "Package invariant check failed:";
    failures = invariantFailures;
  }
]

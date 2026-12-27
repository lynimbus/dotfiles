{
  self,
  hostname,
  username,
  helpers,
}:

let
  nixosCfg = self.nixosConfigurations.${hostname}.config;
  homeCfg = nixosCfg.home-manager.users.${username};

  failedAssertions = assertions: map (a: a.message) (builtins.filter (a: !a.assertion) assertions);

  nixosAssertionFailures = failedAssertions nixosCfg.assertions;
  homeAssertionFailures = failedAssertions homeCfg.assertions;

  # Force evaluation of the system toplevel derivation path without referencing
  # the derivation output (which would trigger a full host system build).
  toplevelDrvPath = builtins.unsafeDiscardStringContext nixosCfg.system.build.toplevel.drvPath;
in
if nixosAssertionFailures != [ ] || homeAssertionFailures != [ ] then
  helpers.mkFailureCheck "check-nixos-eval" [
    {
      header = "NixOS assertions failed:";
      indent = "  ";
      failures = nixosAssertionFailures;
    }
    {
      header = "Home Manager assertions failed:";
      indent = "  ";
      failures = homeAssertionFailures;
    }
  ]
else
  builtins.seq toplevelDrvPath (helpers.mkFailureCheck "check-nixos-eval" [ ])

{
  lib,
  buildGoModule,
  fetchFromGitHub,
  go,
  makeWrapper,
  versionCheckHook,
  bun,
  # The CLI's version is a const of the tagged source itself, which the npm
  # manifests hold to the same value (scripts/version.ts), so the release
  # tag is the only version there is to track. `just bump mygo`
  # (nix-update) moves the version, the source hash and vendorHash in
  # lockstep.
  version ? "1.0.0-beta.11",
  hash ? "sha256-Vwo9cyDGjphj/JGjP+YW/CbeYft53xC1s9upC1InhNM=",
  vendorHash ? "sha256-+Srqu1s8ejSvahHmhVVPP/UHOz74FFBYAGy+BDWc+mE=",
}:

let
  src = fetchFromGitHub {
    owner = "egoist";
    repo = "mygo";
    tag = "v${version}";
    inherit hash;
  };
in
buildGoModule {
  pname = "mygo";
  inherit version;

  inherit src;

  subPackages = [ "cmd/mygo" ];

  # The version is compiled in as a const; there is nothing to inject.
  ldflags = [
    "-s"
    "-w"
  ];

  inherit vendorHash;

  # The tests drive the go tool and bun as subprocesses (dev, build, doctor),
  # which the build sandbox has neither complete nor networked; the version
  # smoke below covers the CLI running at all.
  doCheck = false;

  # mygo dev and mygo build run `go` and `bun` as subprocesses, so put both on
  # PATH directly. go is a forbidden reference in a go build by default, allowed
  # here because the tool exists to run it.
  allowGoReference = true;

  nativeBuildInputs = [ makeWrapper ];

  postInstall = ''
    wrapProgram $out/bin/mygo --prefix PATH : ${
      lib.makeBinPath [
        go
        bun
      ]
    }
    install -Dm644 ${src}/LICENSE $out/share/licenses/mygo/LICENSE
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ versionCheckHook ];

  # Upstream is mid a 1.0.0 prerelease cycle with no stable release after
  # 0.11.1, so the channel is "latest release, prereleases allowed":
  # --version=unstable only stops nix-update filtering prereleases out, and
  # a stable tag still wins when it is newest, so unlike sing-box there is
  # no channel-locking regex. --build reruns versionCheckHook at bump time,
  # so a broken beta fails the bump rather than the next switch.
  passthru.bump = [
    "--version=unstable"
    "--build"
  ];

  meta = {
    description = "CLI that scaffolds, develops and packages MyGo desktop apps";
    homepage = "https://github.com/egoist/mygo";
    changelog = "https://github.com/egoist/mygo/releases/tag/v${version}";
    license = lib.licenses.mit;
    mainProgram = "mygo";
    platforms = [ "x86_64-linux" ];
  };
}

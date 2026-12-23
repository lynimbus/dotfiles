{
  lib,
  stdenvNoCC,
  fetchurl,
  autoPatchelfHook,
  coreutils,
  glibc,
  libgcc,
  patchelfUnstable,
  versionCheckHook,
  version ? "1.15.0-beta.4",
  hash ? "sha256-M5VuNWXEEL/mLtXTG17rIBKDpIJ2dFQD9ZAGF8twPOY=",
}:

let
  serviceCapabilities = lib.concatStringsSep " " [
    "CAP_NET_ADMIN"
    "CAP_NET_RAW"
    "CAP_NET_BIND_SERVICE"
    "CAP_SYS_PTRACE"
    "CAP_DAC_READ_SEARCH"
  ];

  mkService =
    { stateDir, configArgs }:
    ''
      [Unit]
      Description=sing-box service
      Documentation=https://sing-box.sagernet.org
      After=network.target nss-lookup.target network-online.target

      [Service]
      User=sing-box
      StateDirectory=${stateDir}
      CapabilityBoundingSet=${serviceCapabilities}
      AmbientCapabilities=${serviceCapabilities}
      ExecStart=@out@/bin/sing-box -D /var/lib/${stateDir} ${configArgs} run
      ExecReload=@coreutils@/bin/kill -HUP $MAINPID
      Restart=on-failure
      RestartSec=10s
      LimitNOFILE=infinity

      [Install]
      WantedBy=multi-user.target
    '';

  singBoxService = mkService {
    stateDir = "sing-box";
    configArgs = "-C /etc/sing-box";
  };

  singBoxTemplateService = mkService {
    stateDir = "sing-box-%i";
    configArgs = "-c /etc/sing-box/%i.json";
  };
in
stdenvNoCC.mkDerivation {
  pname = "sing-box";
  inherit version;

  src = fetchurl {
    url = "https://github.com/SagerNet/sing-box/releases/download/v${version}/sing-box-${version}-linux-amd64.tar.gz";
    inherit hash;
  };

  sourceRoot = "sing-box-${version}-linux-amd64";

  nativeBuildInputs = [ autoPatchelfHook ];
  # libcronet.so needs libgcc_s and glibc; appendRunpaths preserves rpath through autoPatchelfHook.
  buildInputs = [
    glibc
    libgcc
  ];
  appendRunpaths = [ "${glibc}/lib" ];
  # stdenv's patchelf 0.15.2 corrupts this Go PIE binary; prepend 0.19.x before shrink-rpath and autoPatchelfHook.
  preFixup = ''
    export PATH="${patchelfUnstable}/bin:$PATH"
  '';

  dontConfigure = true;
  dontBuild = true;

  installPhase = ''
        runHook preInstall

        # purego dlopens libcronet.so from os.Executable()'s directory and ignores ELF RUNPATH.
        install -Dm755 sing-box $out/bin/sing-box
        install -Dm644 libcronet.so $out/bin/libcronet.so
        install -Dm644 LICENSE $out/share/licenses/sing-box/LICENSE

        # Upstream tarballs omit systemd/polkit/D-Bus assets; keep capabilities for NixOS's unprivileged sing-box user.
        printf '%s' ${lib.escapeShellArg singBoxService} | install -Dm444 /dev/stdin $out/lib/systemd/system/sing-box.service
        printf '%s' ${lib.escapeShellArg singBoxTemplateService} | install -Dm444 /dev/stdin $out/lib/systemd/system/sing-box@.service

        substituteInPlace $out/lib/systemd/system/sing-box{,@}.service \
          --replace-fail '@out@' "$out" \
          --replace-fail '@coreutils@' "${coreutils}"

        install -Dm444 /dev/stdin $out/share/polkit-1/rules.d/sing-box.rules <<'EOF'
    polkit.addRule(function(action, subject) {
        if ((action.id == "org.freedesktop.resolve1.set-domains" ||
             action.id == "org.freedesktop.resolve1.set-default-route" ||
             action.id == "org.freedesktop.resolve1.set-dns-servers") &&
            subject.user == "sing-box") {
            return polkit.Result.YES;
        }
    });
    EOF

        install -Dm444 /dev/stdin $out/share/dbus-1/system.d/sing-box-split-dns.conf <<'EOF'
    <!DOCTYPE busconfig PUBLIC
            "-//freedesktop//DTD D-BUS Bus Configuration 1.0//EN"
            "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
    <busconfig>
        <policy user="root">
            <allow own="org.freedesktop.resolve1"/>
            <allow send_destination="org.freedesktop.resolve1"/>
            <allow receive_sender="org.freedesktop.resolve1"/>
        </policy>
        <policy user="sing-box">
            <allow own="org.freedesktop.resolve1"/>
            <allow send_destination="org.freedesktop.resolve1"/>
            <allow receive_sender="org.freedesktop.resolve1"/>
        </policy>
    </busconfig>
    EOF

        runHook postInstall
  '';

  doInstallCheck = true;
  nativeInstallCheckInputs = [ versionCheckHook ];
  # sing-box reports its version via subcommand rather than --version.
  versionCheckProgramArg = "version";
  # Verify naive dlopen ignores polluted LD_LIBRARY_PATH and clean-env execution catches patchelf corruption.
  postInstallCheck = ''
    printf '%s\n' '{"outbounds":[{"type":"naive","tag":"check","server":"127.0.0.1","server_port":443,"username":"u","password":"p","tls":{"enabled":true,"server_name":"example.com"}}]}' > naive-check.json
    LD_LIBRARY_PATH=/definitely/not/here $out/bin/sing-box check -c naive-check.json

    if ! version_out=$(env --ignore-environment --chdir=/ \
        --argv0=sing-box "$out/bin/sing-box" version 2>&1); then
      echo "postInstallCheck: 'sing-box version' exited non-zero under a clean env — ELF most likely corrupted by a bad patchelf (see the patchelf-0-19 pin above):" >&2
      printf '%s\n' "$version_out" >&2
      exit 1
    fi
    if ! grep -Fq "sing-box version ${version}" <<< "$version_out"; then
      echo "postInstallCheck: expected 'sing-box version ${version}' in clean-env version output, got:" >&2
      printf '%s\n' "$version_out" >&2
      exit 1
    fi
  '';

  # Track upstream prerelease tags only (keep v? in capture group for fetchurl); --build runs install checks.
  passthru.bump = [
    "--version=unstable"
    "--version-regex=(v?\\d+\\.\\d+\\.\\d+-(?:alpha|beta|rc)\\.\\d+)"
    "--build"
  ];

  meta = {
    description = "Universal proxy platform (upstream unstable prerelease binaries)";
    homepage = "https://sing-box.sagernet.org";
    changelog = "https://github.com/SagerNet/sing-box/releases";
    license = lib.licenses.gpl3Only;
    mainProgram = "sing-box";
    platforms = [ "x86_64-linux" ];
    sourceProvenance = [ lib.sourceTypes.binaryNativeCode ];
  };
}

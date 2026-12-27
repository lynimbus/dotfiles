{
  lib,
  stdenv,
  appimageTools,
  autoPatchelfHook,
  bash,
  coreutils,
  curl,
  fetchurl,
  findutils,
  gawk,
  glibc,
  gnugrep,
  gnused,
  gtk4,
  iproute2,
  iptables,
  kmod,
  libnotify,
  makeWrapper,
  networkmanager,
  nftables,
  procps,
  python3,
  util-linux,
  wineWow64Packages,
  winetricks,
  zenity,
  version ? "1.1.3",
  hash ? "sha256-lNW6UBK7zv3Y1hRzkdJjq/UDZhm0T1Lo54t7AsCVdVw=",
}:

let
  pname = "radmin-vpn-linux";
  wine = wineWow64Packages.stagingFull;

  src = fetchurl {
    url = "https://github.com/baptisterajaut/radmin-vpn-linux/releases/download/v${version}/RadminVPN-Linux-x86_64.AppImage";
    inherit hash;
  };

  appimageContents = appimageTools.extract { inherit pname version src; };

  runtimePath = lib.makeBinPath [
    bash
    coreutils
    curl
    findutils
    gawk
    glibc.bin
    gnugrep
    gnused
    iproute2
    iptables
    kmod
    libnotify
    networkmanager
    nftables
    procps
    python3
    util-linux
    wine
    winetricks
    zenity
  ];
in
stdenv.mkDerivation {
  inherit pname version src;

  dontUnpack = true;
  dontConfigure = true;
  dontBuild = true;

  nativeBuildInputs = [
    autoPatchelfHook
    makeWrapper
  ];

  # rvpn_filter_ui is a GTK4 binary; autoPatchelfHook patches the four Linux
  # ELFs in usr/lib/radmin-vpn and leaves the Windows PE/SYS/DLL files intact.
  buildInputs = [
    gtk4
  ];

  # Do not use appimageTools.wrapType2: bubblewrap's user namespace blocks
  # setuid /run/wrappers/bin/sudo, which radmin-vpn-linux needs to create the
  # radminvpn0 TAP device and configure routes/firewall. Extract the prebuilt
  # scripts and binaries from the release AppImage instead, and symlink the
  # system nixpkgs Wine build so there is zero source compilation and no
  # duplicate bundled Wine closure.
  installPhase = ''
    runHook preInstall

    mkdir -p $out/bin $out/share/${pname}/usr/bin $out/share/${pname}/usr/lib/radmin-vpn
    cp -r ${appimageContents}/usr/bin/. $out/share/${pname}/usr/bin/
    cp -r ${appimageContents}/usr/lib/radmin-vpn/. $out/share/${pname}/usr/lib/radmin-vpn/
    install -m 755 ${appimageContents}/AppRun $out/share/${pname}/AppRun
    chmod +x $out/share/${pname}/usr/bin/run.sh \
      $out/share/${pname}/usr/lib/radmin-vpn/tap_bridge \
      $out/share/${pname}/usr/lib/radmin-vpn/rvpn_filter_ui

    ln -s ${wine} $out/share/${pname}/wine

    substituteInPlace $out/share/${pname}/AppRun \
      --replace-fail 'for term in konsole ' 'for term in ghostty konsole ' \
      --replace-fail 'SELF="$(readlink -f "$0")"' "SELF=\"$out/bin/${pname}\""

    makeWrapper $out/share/${pname}/AppRun $out/bin/${pname} \
      --prefix PATH : "${runtimePath}" \
      --suffix PATH : "/run/wrappers/bin"

    install -m 444 -D ${appimageContents}/radmin-vpn.desktop \
      $out/share/applications/radmin-vpn.desktop
    substituteInPlace $out/share/applications/radmin-vpn.desktop \
      --replace-fail 'Exec=AppRun' "Exec=${pname}"

    install -m 444 -D ${appimageContents}/usr/share/icons/hicolor/256x256/apps/radmin-vpn.png \
      $out/share/icons/hicolor/256x256/apps/radmin-vpn.png

    runHook postInstall
  '';

  doInstallCheck = true;
  installCheckPhase = ''
    runHook preInstallCheck

    test -x "$out/bin/${pname}"
    test -x "$out/share/${pname}/AppRun"
    test -x "$out/share/${pname}/usr/bin/run.sh"
    test -x "$out/share/${pname}/usr/lib/radmin-vpn/tap_bridge"
    test -x "$out/share/${pname}/usr/lib/radmin-vpn/rvpn_filter_ui"
    test -d "$out/share/${pname}/wine"
    bash -n "$out/share/${pname}/AppRun"
    bash -n "$out/share/${pname}/usr/bin/run.sh"
    grep -Fq "SELF=\"$out/bin/${pname}\"" "$out/share/${pname}/AppRun"
    grep -Fq "Exec=${pname}" "$out/share/applications/radmin-vpn.desktop"

    runHook postInstallCheck
  '';

  passthru.bump = [
    "--use-github-releases"
    "--build"
  ];

  meta = {
    description = "Run Radmin VPN on Linux via Wine";
    homepage = "https://github.com/baptisterajaut/radmin-vpn-linux";
    changelog = "https://github.com/baptisterajaut/radmin-vpn-linux/releases/tag/v${version}";
    downloadPage = "https://github.com/baptisterajaut/radmin-vpn-linux/releases";
    license = lib.licenses.gpl3Only;
    platforms = [ "x86_64-linux" ];
    mainProgram = pname;
  };
}

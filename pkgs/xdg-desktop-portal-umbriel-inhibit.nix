{
  lib,
  stdenvNoCC,
  python3,
  gobject-introspection,
  glib,
  wrapGAppsNoGuiHook,
  dbus,
}:

let
  pythonEnv = python3.withPackages (ps: [ ps.pygobject3 ]);
in
stdenvNoCC.mkDerivation {
  pname = "xdg-desktop-portal-umbriel-inhibit";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./xdg-desktop-portal-umbriel-inhibit;
    fileset = ./xdg-desktop-portal-umbriel-inhibit;
  };

  nativeBuildInputs = [
    gobject-introspection
    wrapGAppsNoGuiHook
  ];

  buildInputs = [
    glib
    pythonEnv
  ];

  dontBuild = true;
  dontWrapGApps = true;

  doCheck = true;
  nativeCheckInputs = [ dbus ];
  checkPhase = ''
    runHook preCheck
    ${pythonEnv}/bin/python3 -m unittest discover -s tests -v
    runHook postCheck
  '';

  installPhase = ''
    runHook preInstall

    install -Dm755 portal.py $out/libexec/xdg-desktop-portal-umbriel-inhibit
    sed -i "1s|^#!.*|#!${pythonEnv}/bin/python3|" $out/libexec/xdg-desktop-portal-umbriel-inhibit

    mkdir -p \
      $out/share/xdg-desktop-portal/portals \
      $out/share/dbus-1/services \
      $out/lib/systemd/user

    cat > $out/share/xdg-desktop-portal/portals/umbriel-inhibit.portal <<'EOF'
    [portal]
    DBusName=org.freedesktop.impl.portal.desktop.umbriel-inhibit
    Interfaces=org.freedesktop.impl.portal.Inhibit;
    UseIn=umbriel
    EOF

    cat > $out/share/dbus-1/services/org.freedesktop.impl.portal.desktop.umbriel-inhibit.service <<EOF
    [D-BUS Service]
    Name=org.freedesktop.impl.portal.desktop.umbriel-inhibit
    Exec=$out/libexec/xdg-desktop-portal-umbriel-inhibit
    SystemdService=xdg-desktop-portal-umbriel-inhibit.service
    EOF

    cat > $out/lib/systemd/user/xdg-desktop-portal-umbriel-inhibit.service <<EOF
    [Unit]
    Description=Portal service (Umbriel Inhibit implementation)
    PartOf=graphical-session.target
    After=graphical-session.target

    [Service]
    Type=dbus
    BusName=org.freedesktop.impl.portal.desktop.umbriel-inhibit
    ExecStart=$out/libexec/xdg-desktop-portal-umbriel-inhibit
    Restart=on-failure
    Slice=session.slice
    EOF

    runHook postInstall
  '';

  postFixup = ''
    wrapProgram $out/libexec/xdg-desktop-portal-umbriel-inhibit "''${gappsWrapperArgs[@]}"
  '';

  passthru.bump = null;

  meta = {
    description = "Dedicated XDG Desktop Portal Inhibit backend for Umbriel bridging ScreenSaver and systemd-logind";
    license = lib.licenses.mit;
    platforms = [ "x86_64-linux" ];
  };
}

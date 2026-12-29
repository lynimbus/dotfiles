{
  lib,
  buildGoModule,
  dbus,
}:

let
  pname = "xdg-desktop-portal-umbriel-inhibit";
  version = "0.1.0";

  src = lib.fileset.toSource {
    root = ./xdg-desktop-portal-umbriel-inhibit;
    fileset = lib.fileset.unions [
      ./xdg-desktop-portal-umbriel-inhibit/go.mod
      ./xdg-desktop-portal-umbriel-inhibit/go.sum
      (lib.fileset.fileFilter (file: file.hasExt "go") ./xdg-desktop-portal-umbriel-inhibit)
    ];
  };
in
buildGoModule {
  inherit pname version src;

  vendorHash = "sha256-J7+Yu8yvnuDD/nWnItCHrq3Uc7B3PWW4YmjyU0ty/uI=";

  nativeCheckInputs = [ dbus ];

  doCheck = true;
  preCheck = ''
    go vet ./...
  '';

  postInstall = ''
    install -Dm644 /dev/stdin $out/share/xdg-desktop-portal/portals/umbriel-inhibit.portal <<'EOF'
    [portal]
    DBusName=org.freedesktop.impl.portal.desktop.umbriel-inhibit
    Interfaces=org.freedesktop.impl.portal.Inhibit;
    UseIn=umbriel;
    EOF

    install -Dm644 /dev/stdin $out/share/dbus-1/services/org.freedesktop.impl.portal.desktop.umbriel-inhibit.service <<EOF
    [D-BUS Service]
    Name=org.freedesktop.impl.portal.desktop.umbriel-inhibit
    Exec=$out/bin/${pname}
    SystemdService=${pname}.service
    EOF

    install -Dm644 /dev/stdin $out/lib/systemd/user/${pname}.service <<EOF
    [Unit]
    Description=Portal inhibit backend (umbriel)
    PartOf=graphical-session.target
    After=graphical-session.target
    ConditionEnvironment=WAYLAND_DISPLAY
    StartLimitIntervalSec=0

    [Service]
    Type=dbus
    BusName=org.freedesktop.impl.portal.desktop.umbriel-inhibit
    ExecStart=$out/bin/${pname}
    Restart=on-failure
    RestartSec=5s
    EOF
  '';

  passthru.bump = null;

  meta = {
    description = "Lightweight Go XDG Desktop Portal Inhibit backend for Umbriel";
    license = lib.licenses.mit;
    mainProgram = pname;
    platforms = [ "x86_64-linux" ];
  };
}

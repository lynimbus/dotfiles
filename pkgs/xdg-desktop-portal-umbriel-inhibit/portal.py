#!/usr/bin/env python3
"""XDG Desktop Portal Inhibit backend for Umbriel.

Bridges org.freedesktop.impl.portal.Inhibit to:
  - org.freedesktop.ScreenSaver (Noctalia) for INHIBIT_IDLE and screen-lock monitoring
  - org.freedesktop.login1.Manager.Inhibit (systemd-logind) for INHIBIT_SUSPEND and INHIBIT_LOGOUT
"""

from __future__ import annotations

import logging
import os
import signal
import sys
from dataclasses import dataclass, field

import gi

gi.require_version("Gio", "2.0")
gi.require_version("GLib", "2.0")
from gi.repository import Gio, GLib  # noqa: E402

LOG = logging.getLogger("xdg-desktop-portal-umbriel-inhibit")

PORTAL_BUS_NAME = "org.freedesktop.impl.portal.desktop.umbriel-inhibit"
PORTAL_OBJECT_PATH = "/org/freedesktop/portal/desktop"
PORTAL_INHIBIT_IFACE = "org.freedesktop.impl.portal.Inhibit"
PORTAL_REQUEST_IFACE = "org.freedesktop.impl.portal.Request"
PORTAL_SESSION_IFACE = "org.freedesktop.impl.portal.Session"

SCREENSAVER_BUS_NAME = "org.freedesktop.ScreenSaver"
SCREENSAVER_OBJECT_PATH = "/org/freedesktop/ScreenSaver"
SCREENSAVER_IFACE = "org.freedesktop.ScreenSaver"

LOGIN1_BUS_NAME = "org.freedesktop.login1"
LOGIN1_OBJECT_PATH = "/org/freedesktop/login1"
LOGIN1_MANAGER_IFACE = "org.freedesktop.login1.Manager"

DBUS_BUS_NAME = "org.freedesktop.DBus"
DBUS_OBJECT_PATH = "/org/freedesktop/DBus"
DBUS_IFACE = "org.freedesktop.DBus"

INHIBIT_LOGOUT = 1 << 0  # 1
INHIBIT_SWITCH = 1 << 1  # 2
INHIBIT_SUSPEND = 1 << 2  # 4
INHIBIT_IDLE = 1 << 3  # 8
INHIBIT_ALL_FLAGS = INHIBIT_LOGOUT | INHIBIT_SWITCH | INHIBIT_SUSPEND | INHIBIT_IDLE

SESSION_STATE_RUNNING = 1
INHIBIT_PORTAL_VERSION = 3
SESSION_PORTAL_VERSION = 1

DEFAULT_WHO = "xdg-desktop-portal-umbriel-inhibit"
DEFAULT_REASON = "Application requested inhibit"

INHIBIT_XML = """
<node>
  <interface name="org.freedesktop.impl.portal.Inhibit">
    <method name="Inhibit">
      <arg type="o" name="handle" direction="in"/>
      <arg type="s" name="app_id" direction="in"/>
      <arg type="s" name="window" direction="in"/>
      <arg type="u" name="flags" direction="in"/>
      <arg type="a{sv}" name="options" direction="in"/>
    </method>
    <method name="CreateMonitor">
      <arg type="o" name="handle" direction="in"/>
      <arg type="o" name="session_handle" direction="in"/>
      <arg type="s" name="app_id" direction="in"/>
      <arg type="s" name="window" direction="in"/>
      <arg type="u" name="response" direction="out"/>
      <arg type="a{sv}" name="results" direction="out"/>
    </method>
    <method name="QueryEndResponse">
      <arg type="o" name="session_handle" direction="in"/>
    </method>
    <signal name="StateChanged">
      <arg type="o" name="session_handle"/>
      <arg type="a{sv}" name="state"/>
    </signal>
    <property name="version" type="u" access="read"/>
  </interface>
</node>
"""

REQUEST_XML = """
<node>
  <interface name="org.freedesktop.impl.portal.Request">
    <method name="Close"/>
  </interface>
</node>
"""

SESSION_XML = """
<node>
  <interface name="org.freedesktop.impl.portal.Session">
    <method name="Close"/>
    <signal name="Closed"/>
    <property name="version" type="u" access="read"/>
  </interface>
</node>
"""


@dataclass
class InhibitRequest:
    handle: str
    sender: str
    flags: int
    reg_id: int
    screensaver_cookie: int | None = None
    logind_fds: list[int] = field(default_factory=list)


@dataclass
class MonitorSession:
    session_handle: str
    sender: str
    reg_id: int


class InhibitPortal:
    """Implements org.freedesktop.impl.portal.Inhibit on the session D-Bus."""

    def __init__(
        self,
        session_bus: Gio.DBusConnection,
        system_bus: Gio.DBusConnection | None = None,
        call_timeout_ms: int = 5000,
    ) -> None:
        self.session_bus = session_bus
        self._system_bus = system_bus
        self.call_timeout_ms = call_timeout_ms

        self._inhibit_iface = Gio.DBusNodeInfo.new_for_xml(INHIBIT_XML).interfaces[0]
        self._request_iface = Gio.DBusNodeInfo.new_for_xml(REQUEST_XML).interfaces[0]
        self._session_iface = Gio.DBusNodeInfo.new_for_xml(SESSION_XML).interfaces[0]

        self.requests: dict[str, InhibitRequest] = {}
        self.sessions: dict[str, MonitorSession] = {}

        self._portal_reg_id: int | None = None
        self._name_owner_sub_id: int | None = None
        self._screensaver_sub_id: int | None = None
        self._screensaver_active: bool = False

    def start(self) -> None:
        self._portal_reg_id = self.session_bus.register_object(
            PORTAL_OBJECT_PATH,
            self._inhibit_iface,
            self._on_inhibit_method_call,
            self._on_inhibit_get_property,
            None,
        )
        self._name_owner_sub_id = self.session_bus.signal_subscribe(
            DBUS_BUS_NAME,
            DBUS_IFACE,
            "NameOwnerChanged",
            DBUS_OBJECT_PATH,
            None,
            Gio.DBusSignalFlags.NONE,
            self._on_name_owner_changed,
        )
        self._screensaver_sub_id = self.session_bus.signal_subscribe(
            SCREENSAVER_BUS_NAME,
            SCREENSAVER_IFACE,
            "ActiveChanged",
            None,
            None,
            Gio.DBusSignalFlags.NONE,
            self._on_screensaver_active_changed,
        )
        self._screensaver_active = self._query_screensaver_active()

    def stop(self) -> None:
        for handle in list(self.requests):
            self._release_request(handle)
        for session_handle in list(self.sessions):
            self._close_session(session_handle, emit_closed=False)

        if self._name_owner_sub_id is not None:
            self.session_bus.signal_unsubscribe(self._name_owner_sub_id)
            self._name_owner_sub_id = None
        if self._screensaver_sub_id is not None:
            self.session_bus.signal_unsubscribe(self._screensaver_sub_id)
            self._screensaver_sub_id = None
        if self._portal_reg_id is not None:
            self.session_bus.unregister_object(self._portal_reg_id)
            self._portal_reg_id = None

    def _get_system_bus(self) -> Gio.DBusConnection:
        if self._system_bus is None or self._system_bus.is_closed():
            self._system_bus = Gio.bus_get_sync(Gio.BusType.SYSTEM, None)
        return self._system_bus

    def _query_screensaver_active(self) -> bool:
        try:
            result = self.session_bus.call_sync(
                SCREENSAVER_BUS_NAME,
                SCREENSAVER_OBJECT_PATH,
                SCREENSAVER_IFACE,
                "GetActive",
                None,
                GLib.VariantType("(b)"),
                Gio.DBusCallFlags.NONE,
                self.call_timeout_ms,
                None,
            )
            return bool(result.unpack()[0])
        except GLib.Error as err:
            LOG.debug("ScreenSaver.GetActive unavailable: %s", err.message)
            return False

    def _acquire_screensaver_inhibit(self, who: str, why: str) -> int:
        result = self.session_bus.call_sync(
            SCREENSAVER_BUS_NAME,
            SCREENSAVER_OBJECT_PATH,
            SCREENSAVER_IFACE,
            "Inhibit",
            GLib.Variant("(ss)", (who, why)),
            GLib.VariantType("(u)"),
            Gio.DBusCallFlags.NONE,
            self.call_timeout_ms,
            None,
        )
        return int(result.unpack()[0])

    def _release_screensaver_inhibit(self, cookie: int) -> None:
        try:
            self.session_bus.call_sync(
                SCREENSAVER_BUS_NAME,
                SCREENSAVER_OBJECT_PATH,
                SCREENSAVER_IFACE,
                "UnInhibit",
                GLib.Variant("(u)", (cookie,)),
                None,
                Gio.DBusCallFlags.NONE,
                self.call_timeout_ms,
                None,
            )
        except GLib.Error as err:
            LOG.warning("Failed to release ScreenSaver cookie %d: %s", cookie, err.message)

    def _acquire_logind_inhibit(self, what: str, who: str, why: str) -> int:
        system_bus = self._get_system_bus()
        result, out_fd_list = system_bus.call_with_unix_fd_list_sync(
            LOGIN1_BUS_NAME,
            LOGIN1_OBJECT_PATH,
            LOGIN1_MANAGER_IFACE,
            "Inhibit",
            GLib.Variant("(ssss)", (what, who, why, "block")),
            GLib.VariantType("(h)"),
            Gio.DBusCallFlags.NONE,
            self.call_timeout_ms,
            None,
            None,
        )
        if out_fd_list is None:
            raise RuntimeError("org.freedesktop.login1.Manager.Inhibit returned no file descriptor")
        fd_index = int(result.unpack()[0])
        return out_fd_list.get(fd_index)

    def _close_fd(self, fd: int) -> None:
        try:
            os.close(fd)
        except OSError as err:
            LOG.warning("Failed to close logind inhibit fd %d: %s", fd, err)

    def _on_inhibit_get_property(
        self,
        _connection: Gio.DBusConnection,
        _sender: str,
        _object_path: str,
        _interface_name: str,
        property_name: str,
    ) -> GLib.Variant | None:
        if property_name == "version":
            return GLib.Variant("u", INHIBIT_PORTAL_VERSION)
        return None

    def _on_session_get_property(
        self,
        _connection: Gio.DBusConnection,
        _sender: str,
        _object_path: str,
        _interface_name: str,
        property_name: str,
    ) -> GLib.Variant | None:
        if property_name == "version":
            return GLib.Variant("u", SESSION_PORTAL_VERSION)
        return None

    def _on_inhibit_method_call(
        self,
        _connection: Gio.DBusConnection,
        sender: str,
        _object_path: str,
        _interface_name: str,
        method_name: str,
        parameters: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        if method_name == "Inhibit":
            self._handle_inhibit(sender, parameters, invocation)
        elif method_name == "CreateMonitor":
            self._handle_create_monitor(sender, parameters, invocation)
        elif method_name == "QueryEndResponse":
            self._handle_query_end_response(parameters, invocation)
        else:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.UnknownMethod",
                f"Unknown method: {method_name}",
            )

    def _handle_inhibit(
        self,
        sender: str,
        parameters: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        handle, app_id, _window, flags, options = parameters.unpack()

        if flags == 0 or (flags & ~INHIBIT_ALL_FLAGS) != 0:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.InvalidArgs",
                f"Invalid inhibit flags: {flags}",
            )
            return

        if handle in self.requests:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.InvalidArgs",
                f"Request handle already active: {handle}",
            )
            return

        who = app_id.strip() if isinstance(app_id, str) and app_id.strip() else DEFAULT_WHO
        raw_reason = options.get("reason", "") if isinstance(options, dict) else ""
        why = (
            raw_reason.strip()
            if isinstance(raw_reason, str) and raw_reason.strip()
            else DEFAULT_REASON
        )

        screensaver_cookie: int | None = None
        logind_fds: list[int] = []

        try:
            if flags & INHIBIT_IDLE:
                screensaver_cookie = self._acquire_screensaver_inhibit(who, why)

            logind_what: list[str] = []
            if flags & INHIBIT_SUSPEND:
                logind_what.append("sleep")
            if flags & INHIBIT_LOGOUT:
                logind_what.append("shutdown")

            if logind_what:
                fd = self._acquire_logind_inhibit(":".join(logind_what), who, why)
                logind_fds.append(fd)

            reg_id = self.session_bus.register_object(
                handle,
                self._request_iface,
                self._on_request_method_call,
                None,
                None,
            )
        except Exception as err:
            if screensaver_cookie is not None:
                self._release_screensaver_inhibit(screensaver_cookie)
            for fd in logind_fds:
                self._close_fd(fd)
            LOG.error("Inhibit failed for %s (flags=%d): %s", who, flags, err)
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.Failed",
                f"Failed to acquire inhibit lock: {err}",
            )
            return

        self.requests[handle] = InhibitRequest(
            handle=handle,
            sender=sender,
            flags=flags,
            reg_id=reg_id,
            screensaver_cookie=screensaver_cookie,
            logind_fds=logind_fds,
        )
        LOG.info(
            "Acquired inhibit handle=%s sender=%s who=%s flags=%d cookie=%s fds=%d",
            handle,
            sender,
            who,
            flags,
            screensaver_cookie,
            len(logind_fds),
        )
        invocation.return_value(None)

    def _on_request_method_call(
        self,
        _connection: Gio.DBusConnection,
        _sender: str,
        object_path: str,
        _interface_name: str,
        method_name: str,
        _parameters: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        if method_name == "Close":
            self._release_request(object_path)
            invocation.return_value(None)
        else:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.UnknownMethod",
                f"Unknown method: {method_name}",
            )

    def _release_request(self, handle: str) -> None:
        req = self.requests.pop(handle, None)
        if req is None:
            return

        try:
            self.session_bus.unregister_object(req.reg_id)
        except GLib.Error as err:
            LOG.debug("Failed to unregister request %s: %s", handle, err.message)

        if req.screensaver_cookie is not None:
            self._release_screensaver_inhibit(req.screensaver_cookie)

        for fd in req.logind_fds:
            self._close_fd(fd)

        LOG.info("Released inhibit handle=%s sender=%s flags=%d", handle, req.sender, req.flags)

    def _handle_create_monitor(
        self,
        sender: str,
        parameters: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        _handle, session_handle, _app_id, _window = parameters.unpack()

        if session_handle in self.sessions:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.InvalidArgs",
                f"Session handle already active: {session_handle}",
            )
            return

        try:
            reg_id = self.session_bus.register_object(
                session_handle,
                self._session_iface,
                self._on_session_method_call,
                self._on_session_get_property,
                None,
            )
        except GLib.Error as err:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.Failed",
                f"Failed to register monitor session: {err.message}",
            )
            return

        self.sessions[session_handle] = MonitorSession(
            session_handle=session_handle,
            sender=sender,
            reg_id=reg_id,
        )
        self._screensaver_active = self._query_screensaver_active()
        invocation.return_value(GLib.Variant("(ua{sv})", (0, {})))
        self._emit_state_changed(session_handle)
        LOG.info("Created monitor session=%s sender=%s", session_handle, sender)

    def _on_session_method_call(
        self,
        _connection: Gio.DBusConnection,
        _sender: str,
        object_path: str,
        _interface_name: str,
        method_name: str,
        _parameters: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        if method_name == "Close":
            self._close_session(object_path, emit_closed=True)
            invocation.return_value(None)
        else:
            invocation.return_dbus_error(
                "org.freedesktop.DBus.Error.UnknownMethod",
                f"Unknown method: {method_name}",
            )

    def _close_session(self, session_handle: str, *, emit_closed: bool) -> None:
        session = self.sessions.pop(session_handle, None)
        if session is None:
            return

        if emit_closed:
            try:
                self.session_bus.emit_signal(
                    None,
                    session_handle,
                    PORTAL_SESSION_IFACE,
                    "Closed",
                    None,
                )
            except GLib.Error as err:
                LOG.debug("Failed to emit Closed for %s: %s", session_handle, err.message)

        try:
            self.session_bus.unregister_object(session.reg_id)
        except GLib.Error as err:
            LOG.debug("Failed to unregister session %s: %s", session_handle, err.message)

        LOG.info("Closed monitor session=%s sender=%s", session_handle, session.sender)

    def _handle_query_end_response(
        self,
        parameters: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        (session_handle,) = parameters.unpack()
        LOG.debug("QueryEndResponse received for session=%s", session_handle)
        invocation.return_value(None)

    def _emit_state_changed(self, session_handle: str) -> None:
        state = {
            "screensaver-active": GLib.Variant("b", self._screensaver_active),
            "session-state": GLib.Variant("u", SESSION_STATE_RUNNING),
        }
        try:
            self.session_bus.emit_signal(
                None,
                PORTAL_OBJECT_PATH,
                PORTAL_INHIBIT_IFACE,
                "StateChanged",
                GLib.Variant("(oa{sv})", (session_handle, state)),
            )
        except GLib.Error as err:
            LOG.warning("Failed to emit StateChanged for %s: %s", session_handle, err.message)

    def _on_screensaver_active_changed(
        self,
        _connection: Gio.DBusConnection,
        _sender: str,
        _object_path: str,
        _interface_name: str,
        _signal_name: str,
        parameters: GLib.Variant,
    ) -> None:
        (active,) = parameters.unpack()
        self._screensaver_active = bool(active)
        for session_handle in list(self.sessions):
            self._emit_state_changed(session_handle)

    def _on_name_owner_changed(
        self,
        _connection: Gio.DBusConnection,
        _sender: str,
        _object_path: str,
        _interface_name: str,
        _signal_name: str,
        parameters: GLib.Variant,
    ) -> None:
        _name, old_owner, new_owner = parameters.unpack()
        if not old_owner or new_owner:
            return

        stale_requests = [
            handle for handle, req in self.requests.items() if req.sender == old_owner
        ]
        for handle in stale_requests:
            LOG.info("Caller %s disconnected; releasing inhibit %s", old_owner, handle)
            self._release_request(handle)

        stale_sessions = [
            session_handle
            for session_handle, session in self.sessions.items()
            if session.sender == old_owner
        ]
        for session_handle in stale_sessions:
            LOG.info("Caller %s disconnected; closing monitor %s", old_owner, session_handle)
            self._close_session(session_handle, emit_closed=False)


def main() -> int:
    logging.basicConfig(
        level=os.environ.get("XDP_UMBRIEL_INHIBIT_LOG", "INFO").upper(),
        format="%(levelname)s %(name)s: %(message)s",
    )

    loop = GLib.MainLoop()
    portal: InhibitPortal | None = None
    exit_code = 0

    def on_bus_acquired(connection: Gio.DBusConnection, _name: str) -> None:
        nonlocal portal
        system_bus: Gio.DBusConnection | None = None
        try:
            system_bus = Gio.bus_get_sync(Gio.BusType.SYSTEM, None)
        except GLib.Error as err:
            LOG.warning("System bus unavailable at startup (will retry on demand): %s", err.message)

        portal = InhibitPortal(session_bus=connection, system_bus=system_bus)
        portal.start()

    def on_name_acquired(_connection: Gio.DBusConnection, name: str) -> None:
        LOG.info("Acquired bus name %s", name)

    def on_name_lost(_connection: Gio.DBusConnection | None, name: str) -> None:
        nonlocal exit_code
        LOG.warning("Lost or failed to acquire bus name %s", name)
        if portal is None:
            exit_code = 1
        loop.quit()

    def on_signal() -> bool:
        LOG.info("Received termination signal; shutting down")
        loop.quit()
        return GLib.SOURCE_REMOVE

    GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, signal.SIGTERM, on_signal)
    GLib.unix_signal_add(GLib.PRIORITY_DEFAULT, signal.SIGINT, on_signal)

    owner_id = Gio.bus_own_name(
        Gio.BusType.SESSION,
        PORTAL_BUS_NAME,
        Gio.BusNameOwnerFlags.ALLOW_REPLACEMENT | Gio.BusNameOwnerFlags.REPLACE,
        on_bus_acquired,
        on_name_acquired,
        on_name_lost,
    )

    try:
        loop.run()
    finally:
        if portal is not None:
            portal.stop()
        Gio.bus_unown_name(owner_id)

    return exit_code


if __name__ == "__main__":
    sys.exit(main())

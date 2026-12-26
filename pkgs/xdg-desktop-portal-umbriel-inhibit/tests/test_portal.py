"""D-Bus integration tests for xdg-desktop-portal-umbriel-inhibit."""

from __future__ import annotations

import errno
import os
import select
import subprocess
import sys
import threading
import time
import unittest
from pathlib import Path

import gi

gi.require_version("Gio", "2.0")
gi.require_version("GLib", "2.0")
from gi.repository import Gio, GLib  # noqa: E402

PORTAL_DIR = Path(__file__).resolve().parent.parent
sys.path.insert(0, str(PORTAL_DIR))

import portal  # noqa: E402

MOCK_SCREENSAVER_XML = """
<node>
  <interface name="org.freedesktop.ScreenSaver">
    <method name="Inhibit">
      <arg type="s" name="application_name" direction="in"/>
      <arg type="s" name="reason_for_inhibit" direction="in"/>
      <arg type="u" name="cookie" direction="out"/>
    </method>
    <method name="UnInhibit">
      <arg type="u" name="cookie" direction="in"/>
    </method>
    <method name="GetActive">
      <arg type="b" name="active" direction="out"/>
    </method>
    <signal name="ActiveChanged">
      <arg type="b" name="active"/>
    </signal>
  </interface>
</node>
"""

MOCK_LOGIN1_XML = """
<node>
  <interface name="org.freedesktop.login1.Manager">
    <method name="Inhibit">
      <arg type="s" name="what" direction="in"/>
      <arg type="s" name="who" direction="in"/>
      <arg type="s" name="why" direction="in"/>
      <arg type="s" name="mode" direction="in"/>
      <arg type="h" name="pipe_fd" direction="out"/>
    </method>
  </interface>
</node>
"""


def _pipe_peer_closed(read_fd: int, timeout: float = 1.0) -> bool:
    """Return True when the write end of a pipe has been closed (EOF on read_fd)."""
    deadline = time.monotonic() + timeout
    while time.monotonic() < deadline:
        readable, _, _ = select.select([read_fd], [], [], 0.05)
        if readable:
            data = os.read(read_fd, 1)
            if data == b"":
                return True
    return False


class MockScreenSaver:
    def __init__(self, conn: Gio.DBusConnection) -> None:
        self.conn = conn
        self.active = False
        self.next_cookie = 1
        self.inhibited: dict[int, tuple[str, str]] = {}
        self.uninhibited: list[int] = []
        iface = Gio.DBusNodeInfo.new_for_xml(MOCK_SCREENSAVER_XML).interfaces[0]
        self.reg_id = conn.register_object(
            portal.SCREENSAVER_OBJECT_PATH,
            iface,
            self._on_method_call,
            None,
            None,
        )
        res = conn.call_sync(
            portal.DBUS_BUS_NAME,
            portal.DBUS_OBJECT_PATH,
            portal.DBUS_IFACE,
            "RequestName",
            GLib.Variant("(su)", (portal.SCREENSAVER_BUS_NAME, 0)),
            GLib.VariantType("(u)"),
            Gio.DBusCallFlags.NONE,
            5000,
            None,
        )
        assert res.unpack()[0] == 1, f"Failed to claim {portal.SCREENSAVER_BUS_NAME}"

    def _on_method_call(
        self,
        _conn: Gio.DBusConnection,
        _sender: str,
        _path: str,
        _iface: str,
        method: str,
        params: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        if method == "Inhibit":
            app_name, reason = params.unpack()
            cookie = self.next_cookie
            self.next_cookie += 1
            self.inhibited[cookie] = (app_name, reason)
            invocation.return_value(GLib.Variant("(u)", (cookie,)))
        elif method == "UnInhibit":
            (cookie,) = params.unpack()
            self.inhibited.pop(cookie, None)
            self.uninhibited.append(cookie)
            invocation.return_value(None)
        elif method == "GetActive":
            invocation.return_value(GLib.Variant("(b)", (self.active,)))

    def set_active(self, active: bool) -> None:
        self.active = active
        self.conn.emit_signal(
            None,
            portal.SCREENSAVER_OBJECT_PATH,
            portal.SCREENSAVER_IFACE,
            "ActiveChanged",
            GLib.Variant("(b)", (active,)),
        )

    def close(self) -> None:
        self.conn.unregister_object(self.reg_id)


class MockLogin1:
    def __init__(self, conn: Gio.DBusConnection) -> None:
        self.conn = conn
        self.fail_next = False
        self.locks: list[tuple[str, str, str, str, int]] = []
        iface = Gio.DBusNodeInfo.new_for_xml(MOCK_LOGIN1_XML).interfaces[0]
        self.reg_id = conn.register_object(
            portal.LOGIN1_OBJECT_PATH,
            iface,
            self._on_method_call,
            None,
            None,
        )
        res = conn.call_sync(
            portal.DBUS_BUS_NAME,
            portal.DBUS_OBJECT_PATH,
            portal.DBUS_IFACE,
            "RequestName",
            GLib.Variant("(su)", (portal.LOGIN1_BUS_NAME, 0)),
            GLib.VariantType("(u)"),
            Gio.DBusCallFlags.NONE,
            5000,
            None,
        )
        assert res.unpack()[0] == 1, f"Failed to claim {portal.LOGIN1_BUS_NAME}"

    def _on_method_call(
        self,
        _conn: Gio.DBusConnection,
        _sender: str,
        _path: str,
        _iface: str,
        method: str,
        params: GLib.Variant,
        invocation: Gio.DBusMethodInvocation,
    ) -> None:
        if method == "Inhibit":
            if self.fail_next:
                self.fail_next = False
                invocation.return_dbus_error(
                    "org.freedesktop.DBus.Error.AccessDenied",
                    "Simulated logind failure",
                )
                return
            what, who, why, mode = params.unpack()
            read_fd, write_fd = os.pipe()
            fd_list = Gio.UnixFDList.new()
            idx = fd_list.append(write_fd)
            os.close(write_fd)
            self.locks.append((what, who, why, mode, read_fd))
            invocation.return_value_with_unix_fd_list(GLib.Variant("(h)", (idx,)), fd_list)

    def close(self) -> None:
        for _, _, _, _, read_fd in self.locks:
            try:
                os.close(read_fd)
            except OSError as err:
                if err.errno != errno.EBADF:
                    raise
        self.locks.clear()
        self.conn.unregister_object(self.reg_id)


def _start_private_bus() -> tuple[subprocess.Popen[str], str]:
    proc = subprocess.Popen(
        ["dbus-daemon", "--session", "--nofork", "--print-address=1"],
        stdout=subprocess.PIPE,
        stderr=subprocess.PIPE,
        text=True,
    )
    assert proc.stdout is not None
    address = proc.stdout.readline().strip()
    if not address:
        stderr = proc.stderr.read() if proc.stderr else ""
        proc.kill()
        raise RuntimeError(f"Failed to start dbus-daemon: {stderr}")
    return proc, address


def _connect_bus(address: str) -> Gio.DBusConnection:
    return Gio.DBusConnection.new_for_address_sync(
        address,
        Gio.DBusConnectionFlags.AUTHENTICATION_CLIENT
        | Gio.DBusConnectionFlags.MESSAGE_BUS_CONNECTION,
        None,
        None,
    )


class MockServerThread:
    """Runs MockScreenSaver and MockLogin1 on an isolated GLib.MainContext."""

    def __init__(self, session_addr: str, system_addr: str) -> None:
        self.session_addr = session_addr
        self.system_addr = system_addr
        self.ctx = GLib.MainContext.new()
        self.loop = GLib.MainLoop.new(self.ctx, False)
        self.ready = threading.Event()
        self.error: BaseException | None = None
        self.mock_ss_conn: Gio.DBusConnection | None = None
        self.mock_login1_conn: Gio.DBusConnection | None = None
        self.mock_ss: MockScreenSaver | None = None
        self.mock_login1: MockLogin1 | None = None
        self.thread = threading.Thread(target=self._run, daemon=True)

    def start(self) -> None:
        self.thread.start()
        self.ready.wait(timeout=5.0)
        if self.error is not None:
            raise self.error

    def _run(self) -> None:
        self.ctx.push_thread_default()
        try:
            self.mock_ss_conn = _connect_bus(self.session_addr)
            self.mock_ss = MockScreenSaver(self.mock_ss_conn)
            self.mock_login1_conn = _connect_bus(self.system_addr)
            self.mock_login1 = MockLogin1(self.mock_login1_conn)
        except BaseException as err:
            self.error = err
            self.ready.set()
            self.ctx.pop_thread_default()
            return

        self.ready.set()
        try:
            self.loop.run()
        finally:
            if self.mock_ss is not None:
                self.mock_ss.close()
            if self.mock_login1 is not None:
                self.mock_login1.close()
            for conn in (self.mock_ss_conn, self.mock_login1_conn):
                if conn is not None and not conn.is_closed():
                    conn.close_sync(None)
            self.ctx.pop_thread_default()

    def stop(self) -> None:
        source = GLib.idle_source_new()
        source.set_callback(lambda *_args: (self.loop.quit(), GLib.SOURCE_REMOVE)[1])
        source.attach(self.ctx)
        self.thread.join(timeout=3.0)


class InhibitPortalTest(unittest.TestCase):
    def setUp(self) -> None:
        self.session_proc, self.session_addr = _start_private_bus()
        self.system_proc, self.system_addr = _start_private_bus()

        self.mocks = MockServerThread(self.session_addr, self.system_addr)
        self.mocks.start()
        assert self.mocks.mock_ss is not None
        assert self.mocks.mock_login1 is not None
        self.mock_ss = self.mocks.mock_ss
        self.mock_login1 = self.mocks.mock_login1

        self.loop = GLib.MainLoop()
        self.loop_thread = threading.Thread(target=self.loop.run, daemon=True)

        self.portal_session_conn = _connect_bus(self.session_addr)
        self.portal_system_conn = _connect_bus(self.system_addr)
        self.portal_svc = portal.InhibitPortal(
            session_bus=self.portal_session_conn,
            system_bus=self.portal_system_conn,
        )
        self.portal_svc.start()
        res = self.portal_session_conn.call_sync(
            portal.DBUS_BUS_NAME,
            portal.DBUS_OBJECT_PATH,
            portal.DBUS_IFACE,
            "RequestName",
            GLib.Variant("(su)", (portal.PORTAL_BUS_NAME, 0)),
            GLib.VariantType("(u)"),
            Gio.DBusCallFlags.NONE,
            5000,
            None,
        )
        self.assertEqual(res.unpack()[0], 1)

        self.client_conn = _connect_bus(self.session_addr)
        self.loop_thread.start()

    def tearDown(self) -> None:
        self.portal_svc.stop()

        GLib.idle_add(self.loop.quit)
        self.loop_thread.join(timeout=3)

        self.mocks.stop()

        for conn in (
            self.client_conn,
            self.portal_session_conn,
            self.portal_system_conn,
        ):
            if not conn.is_closed():
                conn.close_sync(None)

        for proc in (self.session_proc, self.system_proc):
            proc.terminate()
            try:
                proc.wait(timeout=3)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait(timeout=3)
            if proc.stdout is not None:
                proc.stdout.close()
            if proc.stderr is not None:
                proc.stderr.close()

    def _call_inhibit(
        self,
        handle: str,
        app_id: str,
        flags: int,
        reason: str = "Watching video",
        conn: Gio.DBusConnection | None = None,
    ) -> None:
        bus = conn or self.client_conn
        bus.call_sync(
            portal.PORTAL_BUS_NAME,
            portal.PORTAL_OBJECT_PATH,
            portal.PORTAL_INHIBIT_IFACE,
            "Inhibit",
            GLib.Variant(
                "(ossua{sv})",
                (handle, app_id, "", flags, {"reason": GLib.Variant("s", reason)}),
            ),
            None,
            Gio.DBusCallFlags.NONE,
            5000,
            None,
        )

    def _close_request(self, handle: str, conn: Gio.DBusConnection | None = None) -> None:
        bus = conn or self.client_conn
        bus.call_sync(
            portal.PORTAL_BUS_NAME,
            handle,
            portal.PORTAL_REQUEST_IFACE,
            "Close",
            None,
            None,
            Gio.DBusCallFlags.NONE,
            5000,
            None,
        )

    def test_combined_suspend_and_idle_inhibit_and_close(self) -> None:
        handle = "/org/freedesktop/portal/desktop/request/1/suspend_idle"
        self._call_inhibit(handle, "org.mozilla.firefox", portal.INHIBIT_SUSPEND | portal.INHIBIT_IDLE)

        self.assertEqual(len(self.mock_ss.inhibited), 1)
        cookie, (ss_app, ss_reason) = next(iter(self.mock_ss.inhibited.items()))
        self.assertEqual(ss_app, "org.mozilla.firefox")
        self.assertEqual(ss_reason, "Watching video")

        self.assertEqual(len(self.mock_login1.locks), 1)
        what, who, why, mode, read_fd = self.mock_login1.locks[0]
        self.assertEqual((what, who, why, mode), ("sleep", "org.mozilla.firefox", "Watching video", "block"))
        self.assertFalse(_pipe_peer_closed(read_fd, timeout=0.1))

        self._close_request(handle)

        self.assertEqual(self.mock_ss.inhibited, {})
        self.assertEqual(self.mock_ss.uninhibited, [cookie])
        self.assertTrue(_pipe_peer_closed(read_fd, timeout=1.0))

    def test_suspend_only_inhibit(self) -> None:
        handle = "/org/freedesktop/portal/desktop/request/1/suspend_only"
        self._call_inhibit(handle, "mpv", portal.INHIBIT_SUSPEND, "Playing media")

        self.assertEqual(self.mock_ss.inhibited, {})
        self.assertEqual(len(self.mock_login1.locks), 1)
        what, who, why, mode, read_fd = self.mock_login1.locks[0]
        self.assertEqual((what, who, why, mode), ("sleep", "mpv", "Playing media", "block"))

        self._close_request(handle)
        self.assertTrue(_pipe_peer_closed(read_fd, timeout=1.0))

    def test_idle_only_inhibit(self) -> None:
        handle = "/org/freedesktop/portal/desktop/request/1/idle_only"
        self._call_inhibit(handle, "zoom", portal.INHIBIT_IDLE, "In a call")

        self.assertEqual(len(self.mock_ss.inhibited), 1)
        self.assertEqual(self.mock_login1.locks, [])

        self._close_request(handle)
        self.assertEqual(self.mock_ss.inhibited, {})

    def test_logout_and_switch_flags(self) -> None:
        h_logout = "/org/freedesktop/portal/desktop/request/1/logout_suspend"
        self._call_inhibit(
            h_logout,
            "editor",
            portal.INHIBIT_LOGOUT | portal.INHIBIT_SUSPEND | portal.INHIBIT_SWITCH,
            "Unsaved files",
        )
        self.assertEqual(len(self.mock_login1.locks), 1)
        what, _, _, mode, read_fd = self.mock_login1.locks[0]
        self.assertEqual(what, "sleep:shutdown")
        self.assertEqual(mode, "block")
        self._close_request(h_logout)
        self.assertTrue(_pipe_peer_closed(read_fd, timeout=1.0))

        h_switch = "/org/freedesktop/portal/desktop/request/1/switch_only"
        self._call_inhibit(h_switch, "app", portal.INHIBIT_SWITCH, "Switch no-op")
        self.assertEqual(self.mock_ss.inhibited, {})
        self.assertEqual(len(self.mock_login1.locks), 1)
        self._close_request(h_switch)

    def test_invalid_flags_rejected(self) -> None:
        for bad_flags in (0, 16, 255):
            with self.assertRaises(GLib.Error):
                self._call_inhibit(
                    f"/org/freedesktop/portal/desktop/request/1/bad_{bad_flags}",
                    "app",
                    bad_flags,
                )

    def test_caller_disconnect_releases_locks(self) -> None:
        ephemeral = _connect_bus(self.session_addr)
        handle = "/org/freedesktop/portal/desktop/request/1/ephemeral"
        self._call_inhibit(
            handle,
            "chromium",
            portal.INHIBIT_SUSPEND | portal.INHIBIT_IDLE,
            "Tab playing video",
            conn=ephemeral,
        )
        self.assertEqual(len(self.mock_ss.inhibited), 1)
        self.assertEqual(len(self.mock_login1.locks), 1)
        read_fd = self.mock_login1.locks[0][4]

        ephemeral.close_sync(None)

        self.assertTrue(_pipe_peer_closed(read_fd, timeout=2.0))
        deadline = time.monotonic() + 2.0
        while self.mock_ss.inhibited and time.monotonic() < deadline:
            time.sleep(0.05)
        self.assertEqual(self.mock_ss.inhibited, {})
        self.assertNotIn(handle, self.portal_svc.requests)

    def test_partial_failure_rolls_back_screensaver_cookie(self) -> None:
        self.mock_login1.fail_next = True
        handle = "/org/freedesktop/portal/desktop/request/1/rollback"
        with self.assertRaises(GLib.Error):
            self._call_inhibit(
                handle,
                "browser",
                portal.INHIBIT_SUSPEND | portal.INHIBIT_IDLE,
            )

        self.assertEqual(self.mock_ss.inhibited, {})
        self.assertEqual(len(self.mock_ss.uninhibited), 1)
        self.assertNotIn(handle, self.portal_svc.requests)

    def test_create_monitor_state_changed_and_query_end_response(self) -> None:
        events: list[tuple[str, dict[str, object]]] = []
        event_cond = threading.Condition()

        def on_state_changed(
            _conn: Gio.DBusConnection,
            _sender: str,
            _path: str,
            _iface: str,
            _sig: str,
            params: GLib.Variant,
        ) -> None:
            session_path, state = params.unpack()
            with event_cond:
                events.append((session_path, state))
                event_cond.notify_all()

        sub_id = self.client_conn.signal_subscribe(
            portal.PORTAL_BUS_NAME,
            portal.PORTAL_INHIBIT_IFACE,
            "StateChanged",
            portal.PORTAL_OBJECT_PATH,
            None,
            Gio.DBusSignalFlags.NONE,
            on_state_changed,
        )
        try:
            req_handle = "/org/freedesktop/portal/desktop/request/1/monitor_req"
            sess_handle = "/org/freedesktop/portal/desktop/session/1/monitor_sess"
            res = self.client_conn.call_sync(
                portal.PORTAL_BUS_NAME,
                portal.PORTAL_OBJECT_PATH,
                portal.PORTAL_INHIBIT_IFACE,
                "CreateMonitor",
                GLib.Variant("(ooss)", (req_handle, sess_handle, "app", "")),
                GLib.VariantType("(ua{sv})"),
                Gio.DBusCallFlags.NONE,
                5000,
                None,
            )
            self.assertEqual(res.unpack(), (0, {}))

            with event_cond:
                event_cond.wait_for(lambda: len(events) >= 1, timeout=2.0)
            self.assertEqual(events[0][0], sess_handle)
            self.assertEqual(events[0][1]["screensaver-active"], False)
            self.assertEqual(events[0][1]["session-state"], 1)

            self.mock_ss.set_active(True)
            with event_cond:
                event_cond.wait_for(lambda: len(events) >= 2, timeout=2.0)
            self.assertEqual(events[1][1]["screensaver-active"], True)

            self.client_conn.call_sync(
                portal.PORTAL_BUS_NAME,
                portal.PORTAL_OBJECT_PATH,
                portal.PORTAL_INHIBIT_IFACE,
                "QueryEndResponse",
                GLib.Variant("(o)", (sess_handle,)),
                None,
                Gio.DBusCallFlags.NONE,
                5000,
                None,
            )

            self.client_conn.call_sync(
                portal.PORTAL_BUS_NAME,
                sess_handle,
                portal.PORTAL_SESSION_IFACE,
                "Close",
                None,
                None,
                Gio.DBusCallFlags.NONE,
                5000,
                None,
            )
            self.assertNotIn(sess_handle, self.portal_svc.sessions)
        finally:
            self.client_conn.signal_unsubscribe(sub_id)

    def test_version_property(self) -> None:
        res = self.client_conn.call_sync(
            portal.PORTAL_BUS_NAME,
            portal.PORTAL_OBJECT_PATH,
            "org.freedesktop.DBus.Properties",
            "Get",
            GLib.Variant("(ss)", (portal.PORTAL_INHIBIT_IFACE, "version")),
            GLib.VariantType("(v)"),
            Gio.DBusCallFlags.NONE,
            5000,
            None,
        )
        self.assertEqual(res.unpack()[0], portal.INHIBIT_PORTAL_VERSION)


class DaemonSubprocessTest(unittest.TestCase):
    def test_daemon_subprocess_lifecycle_and_sigterm(self) -> None:
        session_proc, session_addr = _start_private_bus()
        system_proc, system_addr = _start_private_bus()
        mocks = MockServerThread(session_addr, system_addr)
        mocks.start()
        assert mocks.mock_ss is not None
        assert mocks.mock_login1 is not None

        env = os.environ.copy()
        env["DBUS_SESSION_BUS_ADDRESS"] = session_addr
        env["DBUS_SYSTEM_BUS_ADDRESS"] = system_addr
        daemon_proc = subprocess.Popen(
            [sys.executable, str(PORTAL_DIR / "portal.py")],
            env=env,
            stdout=subprocess.PIPE,
            stderr=subprocess.PIPE,
            text=True,
        )
        client_conn = _connect_bus(session_addr)
        try:
            deadline = time.monotonic() + 5.0
            owned = False
            while time.monotonic() < deadline:
                res = client_conn.call_sync(
                    portal.DBUS_BUS_NAME,
                    portal.DBUS_OBJECT_PATH,
                    portal.DBUS_IFACE,
                    "NameHasOwner",
                    GLib.Variant("(s)", (portal.PORTAL_BUS_NAME,)),
                    GLib.VariantType("(b)"),
                    Gio.DBusCallFlags.NONE,
                    2000,
                    None,
                )
                if res.unpack()[0]:
                    owned = True
                    break
                time.sleep(0.05)
            self.assertTrue(owned, "Daemon did not claim portal bus name in time")

            handle = "/org/freedesktop/portal/desktop/request/1/subproc"
            client_conn.call_sync(
                portal.PORTAL_BUS_NAME,
                portal.PORTAL_OBJECT_PATH,
                portal.PORTAL_INHIBIT_IFACE,
                "Inhibit",
                GLib.Variant(
                    "(ossua{sv})",
                    (
                        handle,
                        "org.chromium.Chromium",
                        "",
                        portal.INHIBIT_SUSPEND | portal.INHIBIT_IDLE,
                        {"reason": GLib.Variant("s", "Video playback")},
                    ),
                ),
                None,
                Gio.DBusCallFlags.NONE,
                5000,
                None,
            )
            self.assertEqual(len(mocks.mock_ss.inhibited), 1)
            self.assertEqual(len(mocks.mock_login1.locks), 1)
            read_fd = mocks.mock_login1.locks[0][4]

            daemon_proc.terminate()
            self.assertEqual(daemon_proc.wait(timeout=5), 0)
            self.assertTrue(_pipe_peer_closed(read_fd, timeout=2.0))
            self.assertEqual(mocks.mock_ss.inhibited, {})
        finally:
            if daemon_proc.poll() is None:
                daemon_proc.kill()
                daemon_proc.wait(timeout=3)
            if daemon_proc.stdout is not None:
                daemon_proc.stdout.close()
            if daemon_proc.stderr is not None:
                daemon_proc.stderr.close()
            if not client_conn.is_closed():
                client_conn.close_sync(None)
            mocks.stop()
            for proc in (session_proc, system_proc):
                proc.terminate()
                try:
                    proc.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    proc.kill()
                    proc.wait(timeout=3)
                if proc.stdout is not None:
                    proc.stdout.close()
                if proc.stderr is not None:
                    proc.stderr.close()


if __name__ == "__main__":
    unittest.main()

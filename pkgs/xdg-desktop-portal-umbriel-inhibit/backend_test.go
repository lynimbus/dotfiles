package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

type login1Call struct {
	what string
	who  string
	why  string
	mode string
	fd   int
}

type fakeInhibitor struct {
	mu sync.Mutex

	nextCookie uint32
	nextFD     int

	screenSaverCalls  []string
	screenSaverActive map[uint32]bool
	uninhibited       []uint32

	login1Calls  []login1Call
	login1Active map[int]string
	closedFDs    []int

	failScreenSaver bool
	failLogin1What  string
	onScreenSaver   func()
}

func newFakeInhibitor() *fakeInhibitor {
	return &fakeInhibitor{
		nextCookie:        100,
		nextFD:            1000,
		screenSaverActive: make(map[uint32]bool),
		login1Active:      make(map[int]string),
	}
}

func (f *fakeInhibitor) InhibitScreenSaver(_ context.Context, appName, reason string) (uint32, error) {
	if f.onScreenSaver != nil {
		f.onScreenSaver()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failScreenSaver {
		return 0, errors.New("screensaver boom")
	}
	f.nextCookie++
	cookie := f.nextCookie
	f.screenSaverCalls = append(f.screenSaverCalls, appName+"|"+reason)
	f.screenSaverActive[cookie] = true
	return cookie, nil
}

func (f *fakeInhibitor) UnInhibitScreenSaver(cookie uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.screenSaverActive, cookie)
	f.uninhibited = append(f.uninhibited, cookie)
	return nil
}

func (f *fakeInhibitor) InhibitLogin1(_ context.Context, what, who, why, mode string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failLogin1What == what {
		return -1, fmt.Errorf("login1 %s boom", what)
	}
	f.nextFD++
	fd := f.nextFD
	f.login1Calls = append(f.login1Calls, login1Call{what: what, who: who, why: why, mode: mode, fd: fd})
	f.login1Active[fd] = what
	return fd, nil
}

func (f *fakeInhibitor) CloseFD(fd int) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.login1Active, fd)
	f.closedFDs = append(f.closedFDs, fd)
	return nil
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func startTestDBusDaemon(t *testing.T) string {
	t.Helper()
	dbusDaemon, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("dbus-daemon not found in PATH")
	}

	dir := t.TempDir()
	sock := filepath.Join(dir, "bus.sock")
	cfg := filepath.Join(dir, "dbus.conf")
	cfgText := fmt.Sprintf(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN"
 "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig>
  <type>session</type>
  <keep_umask/>
  <listen>unix:path=%s</listen>
  <auth>EXTERNAL</auth>
  <policy context="default">
    <allow send_destination="*" eavesdrop="true"/>
    <allow eavesdrop="true"/>
    <allow own="*"/>
    <allow user="*"/>
  </policy>
</busconfig>
`, sock)
	if err := os.WriteFile(cfg, []byte(cfgText), 0o600); err != nil {
		t.Fatalf("write dbus config: %v", err)
	}

	cmd := exec.Command(dbusDaemon, "--config-file="+cfg, "--nofork", "--print-address=1")
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatalf("stdout pipe: %v", err)
	}
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start dbus-daemon: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})

	addr, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil {
		t.Fatalf("read dbus-daemon address: %v", err)
	}
	return strings.TrimSpace(addr)
}

func dialTestBus(t *testing.T, addr string) *dbus.Conn {
	t.Helper()
	conn, err := dbus.Dial(addr)
	if err != nil {
		t.Fatalf("dial dbus %s: %v", addr, err)
	}
	if err := conn.Auth(nil); err != nil {
		_ = conn.Close()
		t.Fatalf("auth dbus: %v", err)
	}
	if err := conn.Hello(); err != nil {
		_ = conn.Close()
		t.Fatalf("hello dbus: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func waitFor(t *testing.T, desc string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", desc)
}

func TestUnitFlagsAndRollback(t *testing.T) {
	addr := startTestDBusDaemon(t)
	conn := dialTestBus(t, addr)
	fake := newFakeInhibitor()
	b := NewBackend(conn, fake, discardLogger())
	t.Cleanup(b.Close)

	owner := dbus.Sender(":1.10")
	other := dbus.Sender(":1.11")

	// All flags combined with explicit reason.
	h1 := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/1_10/t1")
	opts := map[string]dbus.Variant{"reason": dbus.MakeVariant("Playing video")}
	if derr := b.inhibit(owner, h1, "org.example.App", InhibitIdle|InhibitSuspend|InhibitLogout|InhibitSwitch, opts); derr != nil {
		t.Fatalf("inhibit failed: %v", derr)
	}

	fake.mu.Lock()
	if len(fake.screenSaverActive) != 1 || len(fake.login1Active) != 2 {
		t.Fatalf("unexpected active resources: ss=%v login1=%v", fake.screenSaverActive, fake.login1Active)
	}
	if got := fake.screenSaverCalls[0]; got != "org.example.App|Playing video" {
		t.Fatalf("unexpected screensaver call: %q", got)
	}
	if fake.login1Calls[0].what != "sleep" || fake.login1Calls[0].mode != "block" {
		t.Fatalf("unexpected first login1 call: %+v", fake.login1Calls[0])
	}
	if fake.login1Calls[1].what != "shutdown" || fake.login1Calls[1].mode != "block" {
		t.Fatalf("unexpected second login1 call: %+v", fake.login1Calls[1])
	}
	fake.mu.Unlock()

	// Duplicate handle rejected.
	if derr := b.inhibit(owner, h1, "org.example.App", InhibitIdle, nil); derr == nil {
		t.Fatal("expected duplicate handle error")
	}

	// Another caller cannot close h1.
	if derr := b.closeRequest(other, h1); derr == nil || derr.Name != "org.freedesktop.DBus.Error.AccessDenied" {
		t.Fatalf("expected AccessDenied, got %v", derr)
	}

	// Owner close releases all resources and is idempotent.
	if derr := b.closeRequest(owner, h1); derr != nil {
		t.Fatalf("closeRequest failed: %v", derr)
	}
	if derr := b.closeRequest(owner, h1); derr != nil {
		t.Fatalf("second closeRequest should be idempotent, got %v", derr)
	}
	fake.mu.Lock()
	if len(fake.screenSaverActive) != 0 || len(fake.login1Active) != 0 {
		t.Fatalf("resources leaked after close: ss=%v login1=%v", fake.screenSaverActive, fake.login1Active)
	}
	fake.mu.Unlock()

	// Partial failure on shutdown rolls back both ScreenSaver cookie and sleep fd.
	fake.failLogin1What = "shutdown"
	h2 := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/1_10/t2")
	if derr := b.inhibit(owner, h2, "", InhibitIdle|InhibitSuspend|InhibitLogout, nil); derr == nil {
		t.Fatal("expected failure when login1 shutdown fails")
	}
	fake.mu.Lock()
	if len(fake.screenSaverActive) != 0 || len(fake.login1Active) != 0 {
		t.Fatalf("resources leaked after rollback: ss=%v login1=%v", fake.screenSaverActive, fake.login1Active)
	}
	if len(fake.screenSaverCalls) < 2 || !strings.HasPrefix(fake.screenSaverCalls[1], defaultAppName+"|") {
		t.Fatalf("expected default app_id fallback, got %q", fake.screenSaverCalls)
	}
	fake.mu.Unlock()

	// Handle should be reusable after rollback.
	fake.failLogin1What = ""
	if derr := b.inhibit(owner, h2, "org.example.Switch", InhibitSwitch, nil); derr != nil {
		t.Fatalf("INHIBIT_SWITCH should be no-op, got %v", derr)
	}
	fake.mu.Lock()
	if len(fake.screenSaverActive) != 0 || len(fake.login1Active) != 0 {
		t.Fatalf("INHIBIT_SWITCH should not acquire backend inhibitors")
	}
	fake.mu.Unlock()
	if derr := b.closeRequest(owner, h2); derr != nil {
		t.Fatalf("close switch request failed: %v", derr)
	}
}

func TestUnitCloseDuringAcquireRollsBack(t *testing.T) {
	addr := startTestDBusDaemon(t)
	conn := dialTestBus(t, addr)
	fake := newFakeInhibitor()
	b := NewBackend(conn, fake, discardLogger())
	t.Cleanup(b.Close)

	owner := dbus.Sender(":1.42")
	handle := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/1_42/race")
	fake.onScreenSaver = func() {
		// Simulate caller disconnecting while InhibitScreenSaver is in flight.
		b.handleOwnerLost(owner)
	}

	if derr := b.inhibit(owner, handle, "org.example.Race", InhibitIdle|InhibitSuspend, nil); derr == nil {
		t.Fatal("expected error when request closed mid-flight")
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	if len(fake.screenSaverActive) != 0 || len(fake.login1Active) != 0 {
		t.Fatalf("resources leaked on mid-flight close: ss=%v login1=%v", fake.screenSaverActive, fake.login1Active)
	}
	if len(fake.uninhibited) != 1 {
		t.Fatalf("expected acquired cookie to be rolled back, uninhibited=%v", fake.uninhibited)
	}
}

type mockScreenSaver struct {
	mu          sync.Mutex
	nextCookie  uint32
	active      map[uint32]string
	uninhibited []uint32
}

func (m *mockScreenSaver) Inhibit(appName, reason string) (uint32, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.nextCookie++
	c := m.nextCookie
	m.active[c] = appName + "|" + reason
	return c, nil
}

func (m *mockScreenSaver) UnInhibit(cookie uint32) *dbus.Error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.active, cookie)
	m.uninhibited = append(m.uninhibited, cookie)
	return nil
}

type mockPipe struct {
	what      string
	readEnd   *os.File
	writeCopy *os.File
	closedCh  chan struct{}
	closeOnce sync.Once
}

type mockLogin1 struct {
	mu       sync.Mutex
	failWhat string
	pipes    []*mockPipe
}

func (m *mockLogin1) Inhibit(what, who, why, mode string) (dbus.UnixFD, *dbus.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failWhat == what {
		return -1, dbus.MakeFailedError(fmt.Errorf("denied %s", what))
	}
	if mode != "block" {
		return -1, dbus.MakeFailedError(fmt.Errorf("unexpected mode %q", mode))
	}
	_ = who
	_ = why

	r, w, err := os.Pipe()
	if err != nil {
		return -1, dbus.MakeFailedError(err)
	}
	p := &mockPipe{
		what:      what,
		readEnd:   r,
		writeCopy: w,
		closedCh:  make(chan struct{}),
	}
	m.pipes = append(m.pipes, p)

	go func() {
		buf := make([]byte, 1)
		_, _ = r.Read(buf) // Returns EOF when all write ends are closed.
		p.closeOnce.Do(func() { close(p.closedCh) })
		_ = r.Close()
	}()

	return dbus.UnixFD(w.Fd()), nil
}

func (m *mockLogin1) closeServerWriteEnds() []*mockPipe {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]*mockPipe, len(m.pipes))
	copy(out, m.pipes)
	for _, p := range m.pipes {
		if p.writeCopy != nil {
			_ = p.writeCopy.Close()
			p.writeCopy = nil
		}
	}
	return out
}

func TestDBusIntegration(t *testing.T) {
	addr := startTestDBusDaemon(t)

	// Start mock org.freedesktop.ScreenSaver and org.freedesktop.login1 on the test bus.
	mockConn := dialTestBus(t, addr)
	ss := &mockScreenSaver{active: make(map[uint32]string)}
	if err := mockConn.Export(ss, screenSaverPath, screenSaverInterface); err != nil {
		t.Fatalf("export mock ScreenSaver: %v", err)
	}
	if reply, err := mockConn.RequestName(screenSaverBusName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("request mock ScreenSaver name: reply=%d err=%v", reply, err)
	}

	login1 := &mockLogin1{}
	if err := mockConn.Export(login1, login1Path, login1Interface); err != nil {
		t.Fatalf("export mock login1: %v", err)
	}
	if reply, err := mockConn.RequestName(login1BusName, dbus.NameFlagDoNotQueue); err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("request mock login1 name: reply=%d err=%v", reply, err)
	}

	// Start portal backend using real DBusInhibitor against the test bus.
	backendConn := dialTestBus(t, addr)
	inhibitorConn := dialTestBus(t, addr)
	backend := NewBackend(backendConn, &DBusInhibitor{
		sessionConn: inhibitorConn,
		systemConn:  inhibitorConn,
	}, discardLogger())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := backend.Start(ctx); err != nil {
		t.Fatalf("backend.Start: %v", err)
	}
	t.Cleanup(backend.Close)

	client1 := dialTestBus(t, addr)
	client2 := dialTestBus(t, addr)
	portalObj1 := client1.Object(PortalBusName, PortalObjectPath)
	portalObj2 := client2.Object(PortalBusName, PortalObjectPath)

	// Check Inhibit version property == 3.
	propVal, err := portalObj1.GetProperty(InhibitInterfaceName + ".version")
	if err != nil {
		t.Fatalf("get Inhibit.version: %v", err)
	}
	if v, ok := propVal.Value().(uint32); !ok || v != 3 {
		t.Fatalf("expected Inhibit.version=3, got %#v", propVal.Value())
	}

	// Check Introspect works on /org/freedesktop/portal/desktop.
	var xml string
	if err := portalObj1.Call("org.freedesktop.DBus.Introspectable.Introspect", 0).Store(&xml); err != nil {
		t.Fatalf("introspect portal: %v", err)
	}
	if !strings.Contains(xml, InhibitInterfaceName) || !strings.Contains(xml, "StateChanged") {
		t.Fatalf("unexpected introspect xml: %s", xml)
	}

	// Inhibit IDLE|SUSPEND|LOGOUT|SWITCH from client1.
	req1 := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/c1/r1")
	if err := portalObj1.Call(InhibitInterfaceName+".Inhibit", 0, req1, "dev.alma.app", "",
		InhibitIdle|InhibitSuspend|InhibitLogout|InhibitSwitch,
		map[string]dbus.Variant{"reason": dbus.MakeVariant("Active task")}).Err; err != nil {
		t.Fatalf("client1 Inhibit failed: %v", err)
	}

	ss.mu.Lock()
	if len(ss.active) != 1 {
		t.Fatalf("expected 1 ScreenSaver cookie, got %v", ss.active)
	}
	ss.mu.Unlock()
	login1.mu.Lock()
	if len(login1.pipes) != 2 {
		t.Fatalf("expected 2 login1 pipes, got %d", len(login1.pipes))
	}
	login1.mu.Unlock()
	client1Pipes := login1.closeServerWriteEnds()

	// CreateMonitor returns 0 and exposes Session.version == 1.
	sess1 := dbus.ObjectPath("/org/freedesktop/portal/desktop/session/c1/s1")
	var resp uint32
	if err := portalObj1.Call(InhibitInterfaceName+".CreateMonitor", 0,
		dbus.ObjectPath("/org/freedesktop/portal/desktop/request/c1/m1"), sess1, "dev.alma.app", "").Store(&resp); err != nil {
		t.Fatalf("CreateMonitor failed: %v", err)
	}
	if resp != 0 {
		t.Fatalf("expected CreateMonitor response=0, got %d", resp)
	}
	sessObj1 := client1.Object(PortalBusName, sess1)
	sessVer, err := sessObj1.GetProperty(SessionInterfaceName + ".version")
	if err != nil {
		t.Fatalf("get Session.version: %v", err)
	}
	if v, ok := sessVer.Value().(uint32); !ok || v != 1 {
		t.Fatalf("expected Session.version=1, got %#v", sessVer.Value())
	}

	// Listen for StateChanged on client1 and emit ScreenSaver.ActiveChanged(true).
	sigCh := make(chan *dbus.Signal, 8)
	client1.Signal(sigCh)
	if err := client1.AddMatchSignal(
		dbus.WithMatchInterface(InhibitInterfaceName),
		dbus.WithMatchMember("StateChanged"),
		dbus.WithMatchObjectPath(PortalObjectPath),
	); err != nil {
		t.Fatalf("match StateChanged: %v", err)
	}
	if err := mockConn.Emit(screenSaverPath, screenSaverInterface+".ActiveChanged", true); err != nil {
		t.Fatalf("emit ActiveChanged: %v", err)
	}
	select {
	case sig := <-sigCh:
		if sig.Name != InhibitInterfaceName+".StateChanged" {
			t.Fatalf("unexpected signal: %s", sig.Name)
		}
		if gotPath, ok := sig.Body[0].(dbus.ObjectPath); !ok || gotPath != sess1 {
			t.Fatalf("unexpected session_handle in StateChanged: %#v", sig.Body)
		}
		stateMap, ok := sig.Body[1].(map[string]dbus.Variant)
		if !ok {
			t.Fatalf("unexpected state map: %#v", sig.Body[1])
		}
		if active, ok := stateMap["screensaver-active"].Value().(bool); !ok || !active {
			t.Fatalf("expected screensaver-active=true, got %#v", stateMap)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for StateChanged signal")
	}

	// QueryEndResponse succeeds for owner.
	if err := portalObj1.Call(InhibitInterfaceName+".QueryEndResponse", 0, sess1).Err; err != nil {
		t.Fatalf("QueryEndResponse failed: %v", err)
	}

	// client2 cannot close client1's request or session.
	if err := client2.Object(PortalBusName, req1).Call(RequestInterfaceName+".Close", 0).Err; err == nil {
		t.Fatal("expected AccessDenied closing another client's request")
	}
	if err := client2.Object(PortalBusName, sess1).Call(SessionInterfaceName+".Close", 0).Err; err == nil {
		t.Fatal("expected AccessDenied closing another client's session")
	}

	// client2 acquires its own inhibitor and monitor session.
	req2 := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/c2/r1")
	if err := portalObj2.Call(InhibitInterfaceName+".Inhibit", 0, req2, "org.browser", "", InhibitIdle, map[string]dbus.Variant{}).Err; err != nil {
		t.Fatalf("client2 Inhibit failed: %v", err)
	}
	sess2 := dbus.ObjectPath("/org/freedesktop/portal/desktop/session/c2/s1")
	if err := portalObj2.Call(InhibitInterfaceName+".CreateMonitor", 0,
		dbus.ObjectPath("/org/freedesktop/portal/desktop/request/c2/m1"), sess2, "org.browser", "").Store(&resp); err != nil {
		t.Fatalf("client2 CreateMonitor failed: %v", err)
	}

	// Verify explicit Request.Close() releases an inhibitor and pipe fd.
	reqClose := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/c2/close")
	if err := portalObj2.Call(InhibitInterfaceName+".Inhibit", 0, reqClose, "org.close", "", InhibitSuspend, map[string]dbus.Variant{}).Err; err != nil {
		t.Fatalf("client2 suspend Inhibit failed: %v", err)
	}
	login1.mu.Lock()
	closePipe := login1.pipes[len(login1.pipes)-1]
	login1.mu.Unlock()
	if closePipe.writeCopy != nil {
		_ = closePipe.writeCopy.Close()
		closePipe.writeCopy = nil
	}
	if err := client2.Object(PortalBusName, reqClose).Call(RequestInterfaceName+".Close", 0).Err; err != nil {
		t.Fatalf("Request.Close failed: %v", err)
	}
	select {
	case <-closePipe.closedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("login1 suspend pipe was not closed on Request.Close")
	}

	// Listen for Session.Closed on client2 during backend shutdown.
	closedSigCh := make(chan *dbus.Signal, 4)
	client2.Signal(closedSigCh)
	if err := client2.AddMatchSignal(
		dbus.WithMatchInterface(SessionInterfaceName),
		dbus.WithMatchMember("Closed"),
		dbus.WithMatchObjectPath(sess2),
	); err != nil {
		t.Fatalf("match Session.Closed: %v", err)
	}

	// Disconnecting client1 cleans up client1's cookie, pipes, and session, leaving client2 intact.
	_ = client1.Close()
	waitFor(t, "client1 cleanup on disconnect", func() bool {
		ss.mu.Lock()
		defer ss.mu.Unlock()
		return len(ss.active) == 1 && len(ss.uninhibited) == 1
	})
	for _, p := range client1Pipes {
		select {
		case <-p.closedCh:
		case <-time.After(3 * time.Second):
			t.Fatalf("login1 pipe %q was not closed on client disconnect", p.what)
		}
	}

	// Test partial failure rollback over real D-Bus.
	login1.mu.Lock()
	login1.failWhat = "shutdown"
	login1.mu.Unlock()
	reqFail := dbus.ObjectPath("/org/freedesktop/portal/desktop/request/c2/fail")
	if err := portalObj2.Call(InhibitInterfaceName+".Inhibit", 0, reqFail, "org.fail", "", InhibitIdle|InhibitLogout, map[string]dbus.Variant{}).Err; err == nil {
		t.Fatal("expected rollback error on shutdown failure")
	}
	ss.mu.Lock()
	if len(ss.active) != 1 || len(ss.uninhibited) != 2 {
		t.Fatalf("expected failed request cookie rolled back: active=%v uninhibited=%v", ss.active, ss.uninhibited)
	}
	ss.mu.Unlock()

	// Closing backend emits Session.Closed on client2 and releases client2's cookie.
	backend.Close()
	select {
	case sig := <-closedSigCh:
		if sig.Name != SessionInterfaceName+".Closed" {
			t.Fatalf("unexpected signal: %s", sig.Name)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Session.Closed on shutdown")
	}
	ss.mu.Lock()
	if len(ss.active) != 0 {
		t.Fatalf("expected all ScreenSaver cookies released on shutdown, got %v", ss.active)
	}
	ss.mu.Unlock()
}

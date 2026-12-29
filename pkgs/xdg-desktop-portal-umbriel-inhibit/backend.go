package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"syscall"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	PortalBusName        = "org.freedesktop.impl.portal.desktop.umbriel-inhibit"
	PortalObjectPath     = dbus.ObjectPath("/org/freedesktop/portal/desktop")
	InhibitInterfaceName = "org.freedesktop.impl.portal.Inhibit"
	RequestInterfaceName = "org.freedesktop.impl.portal.Request"
	SessionInterfaceName = "org.freedesktop.impl.portal.Session"

	InhibitInterfaceVersion uint32 = 3
	SessionInterfaceVersion uint32 = 1

	InhibitLogout  uint32 = 1
	InhibitSwitch  uint32 = 2
	InhibitSuspend uint32 = 4
	InhibitIdle    uint32 = 8

	screenSaverBusName   = "org.freedesktop.ScreenSaver"
	screenSaverPath      = dbus.ObjectPath("/org/freedesktop/ScreenSaver")
	screenSaverInterface = "org.freedesktop.ScreenSaver"

	login1BusName   = "org.freedesktop.login1"
	login1Path      = dbus.ObjectPath("/org/freedesktop/login1")
	login1Interface = "org.freedesktop.login1.Manager"

	defaultAppName = "xdg-desktop-portal-umbriel-inhibit"
)

// Inhibitor acquires and releases underlying idle/power inhibitors.
type Inhibitor interface {
	InhibitScreenSaver(ctx context.Context, appName, reason string) (uint32, error)
	UnInhibitScreenSaver(cookie uint32) error
	InhibitLogin1(ctx context.Context, what, who, why, mode string) (int, error)
	CloseFD(fd int) error
}

// DBusInhibitor forwards inhibition requests to org.freedesktop.ScreenSaver
// and org.freedesktop.login1.Manager over D-Bus.
type DBusInhibitor struct {
	sessionConn *dbus.Conn
	systemConn  *dbus.Conn
}

func (d *DBusInhibitor) InhibitScreenSaver(ctx context.Context, appName, reason string) (uint32, error) {
	if d.sessionConn == nil {
		return 0, errors.New("session bus not connected")
	}
	var cookie uint32
	obj := d.sessionConn.Object(screenSaverBusName, screenSaverPath)
	err := obj.CallWithContext(ctx, screenSaverInterface+".Inhibit", 0, appName, reason).Store(&cookie)
	if err != nil {
		return 0, fmt.Errorf("ScreenSaver.Inhibit: %w", err)
	}
	return cookie, nil
}

func (d *DBusInhibitor) UnInhibitScreenSaver(cookie uint32) error {
	if d.sessionConn == nil {
		return errors.New("session bus not connected")
	}
	obj := d.sessionConn.Object(screenSaverBusName, screenSaverPath)
	if err := obj.Call(screenSaverInterface+".UnInhibit", 0, cookie).Err; err != nil {
		return fmt.Errorf("ScreenSaver.UnInhibit(%d): %w", cookie, err)
	}
	return nil
}

func (d *DBusInhibitor) InhibitLogin1(ctx context.Context, what, who, why, mode string) (int, error) {
	if d.systemConn == nil {
		return -1, errors.New("system bus not connected")
	}
	var fd dbus.UnixFD
	obj := d.systemConn.Object(login1BusName, login1Path)
	err := obj.CallWithContext(ctx, login1Interface+".Inhibit", 0, what, who, why, mode).Store(&fd)
	if err != nil {
		return -1, fmt.Errorf("login1.Inhibit(%s): %w", what, err)
	}
	if int(fd) < 0 {
		return -1, fmt.Errorf("login1.Inhibit(%s): invalid fd %d", what, fd)
	}
	return int(fd), nil
}

func (d *DBusInhibitor) CloseFD(fd int) error {
	if fd < 0 {
		return nil
	}
	return syscall.Close(fd)
}

type heldResources struct {
	hasCookie bool
	cookie    uint32
	fds       []int
}

type activeRequest struct {
	owner     dbus.Sender
	handle    dbus.ObjectPath
	resources heldResources
	exported  bool
	closed    bool
}

type activeSession struct {
	owner  dbus.Sender
	handle dbus.ObjectPath
}

// Backend implements org.freedesktop.impl.portal.{Inhibit,Request,Session}.
type Backend struct {
	conn      *dbus.Conn
	inhibitor Inhibitor
	logger    *slog.Logger

	mu       sync.Mutex
	requests map[dbus.ObjectPath]*activeRequest
	sessions map[dbus.ObjectPath]*activeSession
	stopping bool

	signalCh   chan *dbus.Signal
	cancelLoop context.CancelFunc
	wg         sync.WaitGroup
	closeOnce  sync.Once
}

// NewBackend creates a portal inhibit backend bound to conn.
func NewBackend(conn *dbus.Conn, inhibitor Inhibitor, logger *slog.Logger) *Backend {
	if logger == nil {
		logger = slog.Default()
	}
	return &Backend{
		conn:      conn,
		inhibitor: inhibitor,
		logger:    logger,
		requests:  make(map[dbus.ObjectPath]*activeRequest),
		sessions:  make(map[dbus.ObjectPath]*activeSession),
	}
}

// Start exports D-Bus objects, starts watching NameOwnerChanged and
// ScreenSaver.ActiveChanged, and requests the portal well-known bus name.
func (b *Backend) Start(ctx context.Context) error {
	inhibitObj := &inhibitInterface{backend: b}
	if err := b.conn.Export(inhibitObj, PortalObjectPath, InhibitInterfaceName); err != nil {
		return fmt.Errorf("export %s: %w", InhibitInterfaceName, err)
	}
	_, err := prop.Export(b.conn, PortalObjectPath, map[string]map[string]*prop.Prop{
		InhibitInterfaceName: {
			"version": {
				Value:    InhibitInterfaceVersion,
				Writable: false,
				Emit:     prop.EmitConst,
			},
		},
	})
	if err != nil {
		return fmt.Errorf("export %s properties: %w", InhibitInterfaceName, err)
	}
	node := &introspect.Node{
		Name: string(PortalObjectPath),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name:    InhibitInterfaceName,
				Methods: introspect.Methods(inhibitObj),
				Signals: []introspect.Signal{
					{
						Name: "StateChanged",
						Args: []introspect.Arg{
							{Name: "session_handle", Type: "o"},
							{Name: "state", Type: "a{sv}"},
						},
					},
				},
				Properties: []introspect.Property{
					{Name: "version", Type: "u", Access: "read"},
				},
			},
		},
	}
	if err := b.conn.Export(introspect.NewIntrospectable(node), PortalObjectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		return fmt.Errorf("export introspectable: %w", err)
	}

	if err := b.conn.AddMatchSignal(
		dbus.WithMatchInterface("org.freedesktop.DBus"),
		dbus.WithMatchMember("NameOwnerChanged"),
	); err != nil {
		return fmt.Errorf("match NameOwnerChanged: %w", err)
	}
	if err := b.conn.AddMatchSignal(
		dbus.WithMatchInterface(screenSaverInterface),
		dbus.WithMatchMember("ActiveChanged"),
		dbus.WithMatchObjectPath(screenSaverPath),
	); err != nil {
		return fmt.Errorf("match ScreenSaver.ActiveChanged: %w", err)
	}

	loopCtx, cancel := context.WithCancel(ctx)
	b.cancelLoop = cancel
	b.signalCh = make(chan *dbus.Signal, 32)
	b.conn.Signal(b.signalCh)
	b.wg.Add(1)
	go b.watchSignals(loopCtx)

	reply, err := b.conn.RequestName(PortalBusName, dbus.NameFlagDoNotQueue)
	if err != nil {
		b.Close()
		return fmt.Errorf("request bus name %s: %w", PortalBusName, err)
	}
	if reply != dbus.RequestNameReplyPrimaryOwner {
		b.Close()
		return fmt.Errorf("bus name %s already owned (reply=%d)", PortalBusName, reply)
	}
	return nil
}

// Close stops signal watching, closes all sessions (emitting Closed), releases
// all held ScreenSaver cookies and logind fds, and releases the bus name.
func (b *Backend) Close() {
	b.closeOnce.Do(func() {
		if b.cancelLoop != nil {
			b.cancelLoop()
		}
		if b.signalCh != nil {
			b.conn.RemoveSignal(b.signalCh)
		}
		b.wg.Wait()

		b.mu.Lock()
		b.stopping = true
		reqs := make([]*activeRequest, 0, len(b.requests))
		for handle, req := range b.requests {
			req.closed = true
			reqs = append(reqs, req)
			delete(b.requests, handle)
		}
		sessions := make([]*activeSession, 0, len(b.sessions))
		for handle, sess := range b.sessions {
			sessions = append(sessions, sess)
			delete(b.sessions, handle)
		}
		b.mu.Unlock()

		for _, sess := range sessions {
			b.emitSessionClosed(sess.handle)
			b.unexportSession(sess.handle)
		}
		for _, req := range reqs {
			if req.exported {
				b.unexportRequest(req.handle)
			}
			b.releaseResources(req.resources)
		}

		b.unexportPortal()
		if _, err := b.conn.ReleaseName(PortalBusName); err != nil {
			b.logger.Debug("release bus name failed", "err", err)
		}
	})
}

func (b *Backend) watchSignals(ctx context.Context) {
	defer b.wg.Done()
	for {
		select {
		case <-ctx.Done():
			return
		case sig := <-b.signalCh:
			if sig == nil {
				continue
			}
			switch sig.Name {
			case "org.freedesktop.DBus.NameOwnerChanged":
				if len(sig.Body) != 3 {
					continue
				}
				name, ok1 := sig.Body[0].(string)
				oldOwner, ok2 := sig.Body[1].(string)
				newOwner, ok3 := sig.Body[2].(string)
				if !ok1 || !ok2 || !ok3 {
					continue
				}
				if newOwner == "" && oldOwner != "" && strings.HasPrefix(name, ":") {
					b.handleOwnerLost(dbus.Sender(oldOwner))
				}
			case screenSaverInterface + ".ActiveChanged":
				if len(sig.Body) != 1 {
					continue
				}
				active, ok := sig.Body[0].(bool)
				if !ok {
					continue
				}
				b.broadcastStateChanged(active)
			}
		}
	}
}

func (b *Backend) handleOwnerLost(owner dbus.Sender) {
	b.mu.Lock()
	var reqs []*activeRequest
	for handle, req := range b.requests {
		if req.owner == owner {
			req.closed = true
			reqs = append(reqs, req)
			delete(b.requests, handle)
		}
	}
	var sessions []*activeSession
	for handle, sess := range b.sessions {
		if sess.owner == owner {
			sessions = append(sessions, sess)
			delete(b.sessions, handle)
		}
	}
	b.mu.Unlock()

	for _, sess := range sessions {
		b.logger.Debug("cleaning up session for disconnected caller", "session", sess.handle, "owner", owner)
		b.unexportSession(sess.handle)
	}
	for _, req := range reqs {
		b.logger.Debug("cleaning up inhibit request for disconnected caller", "request", req.handle, "owner", owner)
		if req.exported {
			b.unexportRequest(req.handle)
		}
		b.releaseResources(req.resources)
	}
}

func (b *Backend) broadcastStateChanged(active bool) {
	b.mu.Lock()
	handles := make([]dbus.ObjectPath, 0, len(b.sessions))
	for handle := range b.sessions {
		handles = append(handles, handle)
	}
	b.mu.Unlock()

	state := map[string]dbus.Variant{
		"screensaver-active": dbus.MakeVariant(active),
	}
	for _, handle := range handles {
		if err := b.conn.Emit(PortalObjectPath, InhibitInterfaceName+".StateChanged", handle, state); err != nil {
			b.logger.Warn("emit StateChanged failed", "session", handle, "err", err)
		}
	}
}

func (b *Backend) emitSessionClosed(handle dbus.ObjectPath) {
	if err := b.conn.Emit(handle, SessionInterfaceName+".Closed"); err != nil {
		b.logger.Debug("emit Session.Closed failed", "session", handle, "err", err)
	}
}

func (b *Backend) acquireResources(ctx context.Context, flags uint32, who, why string) (heldResources, error) {
	var res heldResources

	if flags&InhibitIdle != 0 {
		cookie, err := b.inhibitor.InhibitScreenSaver(ctx, who, why)
		if err != nil {
			b.releaseResources(res)
			return heldResources{}, err
		}
		res.hasCookie = true
		res.cookie = cookie
	}
	if flags&InhibitSuspend != 0 {
		fd, err := b.inhibitor.InhibitLogin1(ctx, "sleep", who, why, "block")
		if err != nil {
			b.releaseResources(res)
			return heldResources{}, err
		}
		res.fds = append(res.fds, fd)
	}
	if flags&InhibitLogout != 0 {
		fd, err := b.inhibitor.InhibitLogin1(ctx, "shutdown", who, why, "block")
		if err != nil {
			b.releaseResources(res)
			return heldResources{}, err
		}
		res.fds = append(res.fds, fd)
	}
	if flags&InhibitSwitch != 0 {
		b.logger.Debug("INHIBIT_SWITCH requested; treating as no-op", "who", who)
	}
	return res, nil
}

func (b *Backend) releaseResources(res heldResources) {
	if res.hasCookie {
		if err := b.inhibitor.UnInhibitScreenSaver(res.cookie); err != nil {
			b.logger.Warn("ScreenSaver.UnInhibit failed", "cookie", res.cookie, "err", err)
		}
	}
	for _, fd := range res.fds {
		if err := b.inhibitor.CloseFD(fd); err != nil {
			b.logger.Warn("close logind inhibitor fd failed", "fd", fd, "err", err)
		}
	}
}

func (b *Backend) exportRequest(req *activeRequest) error {
	obj := &requestObject{backend: b, handle: req.handle}
	if err := b.conn.Export(obj, req.handle, RequestInterfaceName); err != nil {
		return err
	}
	node := &introspect.Node{
		Name: string(req.handle),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			{
				Name:    RequestInterfaceName,
				Methods: introspect.Methods(obj),
			},
		},
	}
	if err := b.conn.Export(introspect.NewIntrospectable(node), req.handle, "org.freedesktop.DBus.Introspectable"); err != nil {
		_ = b.conn.Export(nil, req.handle, RequestInterfaceName)
		return err
	}
	return nil
}

func (b *Backend) unexportRequest(handle dbus.ObjectPath) {
	if err := b.conn.Export(nil, handle, "org.freedesktop.DBus.Introspectable"); err != nil {
		b.logger.Debug("unexport request introspectable failed", "request", handle, "err", err)
	}
	if err := b.conn.Export(nil, handle, RequestInterfaceName); err != nil {
		b.logger.Debug("unexport request failed", "request", handle, "err", err)
	}
}

func (b *Backend) exportSession(sess *activeSession) error {
	obj := &sessionObject{backend: b, handle: sess.handle}
	if err := b.conn.Export(obj, sess.handle, SessionInterfaceName); err != nil {
		return err
	}
	_, err := prop.Export(b.conn, sess.handle, map[string]map[string]*prop.Prop{
		SessionInterfaceName: {
			"version": {
				Value:    SessionInterfaceVersion,
				Writable: false,
				Emit:     prop.EmitConst,
			},
		},
	})
	if err != nil {
		_ = b.conn.Export(nil, sess.handle, SessionInterfaceName)
		return err
	}
	node := &introspect.Node{
		Name: string(sess.handle),
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name:    SessionInterfaceName,
				Methods: introspect.Methods(obj),
				Signals: []introspect.Signal{
					{Name: "Closed"},
				},
				Properties: []introspect.Property{
					{Name: "version", Type: "u", Access: "read"},
				},
			},
		},
	}
	if err := b.conn.Export(introspect.NewIntrospectable(node), sess.handle, "org.freedesktop.DBus.Introspectable"); err != nil {
		_ = b.conn.Export(nil, sess.handle, "org.freedesktop.DBus.Properties")
		_ = b.conn.Export(nil, sess.handle, SessionInterfaceName)
		return err
	}
	return nil
}

func (b *Backend) unexportSession(handle dbus.ObjectPath) {
	if err := b.conn.Export(nil, handle, "org.freedesktop.DBus.Introspectable"); err != nil {
		b.logger.Debug("unexport session introspectable failed", "session", handle, "err", err)
	}
	if err := b.conn.Export(nil, handle, "org.freedesktop.DBus.Properties"); err != nil {
		b.logger.Debug("unexport session properties failed", "session", handle, "err", err)
	}
	if err := b.conn.Export(nil, handle, SessionInterfaceName); err != nil {
		b.logger.Debug("unexport session failed", "session", handle, "err", err)
	}
}

func (b *Backend) unexportPortal() {
	_ = b.conn.Export(nil, PortalObjectPath, "org.freedesktop.DBus.Introspectable")
	_ = b.conn.Export(nil, PortalObjectPath, "org.freedesktop.DBus.Properties")
	_ = b.conn.Export(nil, PortalObjectPath, InhibitInterfaceName)
}

func (b *Backend) inhibit(sender dbus.Sender, handle dbus.ObjectPath, appID string, flags uint32, options map[string]dbus.Variant) *dbus.Error {
	if !handle.IsValid() || handle == "/" {
		return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"invalid request handle"})
	}

	b.mu.Lock()
	if b.stopping {
		b.mu.Unlock()
		return dbus.MakeFailedError(errors.New("portal backend shutting down"))
	}
	if _, exists := b.requests[handle]; exists {
		b.mu.Unlock()
		return dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"request handle already active"})
	}
	req := &activeRequest{
		owner:  sender,
		handle: handle,
	}
	b.requests[handle] = req
	b.mu.Unlock()

	knownMask := InhibitLogout | InhibitSwitch | InhibitSuspend | InhibitIdle
	if unknown := flags &^ knownMask; unknown != 0 {
		b.logger.Debug("ignoring unknown inhibit flag bits", "unknown", unknown)
	}

	who := appID
	if who == "" {
		who = defaultAppName
	}
	why := extractReason(options, who)

	res, err := b.acquireResources(context.Background(), flags, who, why)
	if err != nil {
		b.mu.Lock()
		if cur, ok := b.requests[handle]; ok && cur == req {
			delete(b.requests, handle)
		}
		b.mu.Unlock()
		b.logger.Warn("inhibit failed", "handle", handle, "app_id", appID, "flags", flags, "err", err)
		return dbus.MakeFailedError(err)
	}

	b.mu.Lock()
	if req.closed || b.stopping {
		if cur, ok := b.requests[handle]; ok && cur == req {
			delete(b.requests, handle)
		}
		b.mu.Unlock()
		b.releaseResources(res)
		return dbus.MakeFailedError(errors.New("request closed before completion"))
	}
	if err := b.exportRequest(req); err != nil {
		if cur, ok := b.requests[handle]; ok && cur == req {
			delete(b.requests, handle)
		}
		b.mu.Unlock()
		b.releaseResources(res)
		return dbus.MakeFailedError(fmt.Errorf("export request object: %w", err))
	}
	req.resources = res
	req.exported = true
	b.mu.Unlock()

	b.logger.Debug("inhibit acquired", "handle", handle, "owner", sender, "app_id", who, "flags", flags)
	return nil
}

func (b *Backend) closeRequest(sender dbus.Sender, handle dbus.ObjectPath) *dbus.Error {
	b.mu.Lock()
	req, ok := b.requests[handle]
	if !ok {
		b.mu.Unlock()
		return nil
	}
	if req.owner != sender {
		b.mu.Unlock()
		return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []any{"request owned by another caller"})
	}
	req.closed = true
	delete(b.requests, handle)
	res := req.resources
	exported := req.exported
	b.mu.Unlock()

	if exported {
		b.unexportRequest(handle)
	}
	b.releaseResources(res)
	b.logger.Debug("inhibit released", "handle", handle, "owner", sender)
	return nil
}

func (b *Backend) createMonitor(sender dbus.Sender, sessionHandle dbus.ObjectPath, appID string) (uint32, *dbus.Error) {
	if !sessionHandle.IsValid() || sessionHandle == "/" {
		return 1, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"invalid session handle"})
	}

	b.mu.Lock()
	if b.stopping {
		b.mu.Unlock()
		return 2, dbus.MakeFailedError(errors.New("portal backend shutting down"))
	}
	if _, exists := b.sessions[sessionHandle]; exists {
		b.mu.Unlock()
		return 1, dbus.NewError("org.freedesktop.DBus.Error.InvalidArgs", []any{"session handle already active"})
	}
	sess := &activeSession{
		owner:  sender,
		handle: sessionHandle,
	}
	if err := b.exportSession(sess); err != nil {
		b.mu.Unlock()
		return 2, dbus.MakeFailedError(fmt.Errorf("export session object: %w", err))
	}
	b.sessions[sessionHandle] = sess
	b.mu.Unlock()

	b.logger.Debug("monitor session created", "session", sessionHandle, "owner", sender, "app_id", appID)
	return 0, nil
}

func (b *Backend) closeSession(sender dbus.Sender, handle dbus.ObjectPath) *dbus.Error {
	b.mu.Lock()
	sess, ok := b.sessions[handle]
	if !ok {
		b.mu.Unlock()
		return nil
	}
	if sess.owner != sender {
		b.mu.Unlock()
		return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []any{"session owned by another caller"})
	}
	delete(b.sessions, handle)
	b.mu.Unlock()

	b.unexportSession(handle)
	b.logger.Debug("monitor session closed", "session", handle, "owner", sender)
	return nil
}

func (b *Backend) queryEndResponse(sender dbus.Sender, sessionHandle dbus.ObjectPath) *dbus.Error {
	b.mu.Lock()
	sess, ok := b.sessions[sessionHandle]
	b.mu.Unlock()
	if ok && sess.owner != sender {
		return dbus.NewError("org.freedesktop.DBus.Error.AccessDenied", []any{"session owned by another caller"})
	}
	b.logger.Debug("query end response acknowledged", "session", sessionHandle, "owner", sender, "known", ok)
	return nil
}

func extractReason(options map[string]dbus.Variant, who string) string {
	if options != nil {
		if v, ok := options["reason"]; ok {
			if s, ok := v.Value().(string); ok && s != "" {
				return s
			}
		}
	}
	return "Inhibited by " + who
}

type inhibitInterface struct {
	backend *Backend
}

func (i *inhibitInterface) Inhibit(
	sender dbus.Sender,
	handle dbus.ObjectPath,
	appID string,
	_ string,
	flags uint32,
	options map[string]dbus.Variant,
) *dbus.Error {
	return i.backend.inhibit(sender, handle, appID, flags, options)
}

func (i *inhibitInterface) CreateMonitor(
	sender dbus.Sender,
	_ dbus.ObjectPath,
	sessionHandle dbus.ObjectPath,
	appID string,
	_ string,
) (uint32, *dbus.Error) {
	return i.backend.createMonitor(sender, sessionHandle, appID)
}

func (i *inhibitInterface) QueryEndResponse(sender dbus.Sender, sessionHandle dbus.ObjectPath) *dbus.Error {
	return i.backend.queryEndResponse(sender, sessionHandle)
}

type requestObject struct {
	backend *Backend
	handle  dbus.ObjectPath
}

func (r *requestObject) Close(sender dbus.Sender) *dbus.Error {
	return r.backend.closeRequest(sender, r.handle)
}

type sessionObject struct {
	backend *Backend
	handle  dbus.ObjectPath
}

func (s *sessionObject) Close(sender dbus.Sender) *dbus.Error {
	return s.backend.closeSession(sender, s.handle)
}

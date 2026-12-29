package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/godbus/dbus/v5"
)

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	if err := run(logger); err != nil {
		logger.Error("fatal error", "err", err)
		os.Exit(1)
	}
}

func run(logger *slog.Logger) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	sessionConn, err := dbus.ConnectSessionBus()
	if err != nil {
		return fmt.Errorf("connect session bus: %w", err)
	}
	defer func() {
		if err := sessionConn.Close(); err != nil {
			logger.Warn("close session bus failed", "err", err)
		}
	}()

	systemConn, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("connect system bus: %w", err)
	}
	defer func() {
		if err := systemConn.Close(); err != nil {
			logger.Warn("close system bus failed", "err", err)
		}
	}()

	inhibitor := &DBusInhibitor{
		sessionConn: sessionConn,
		systemConn:  systemConn,
	}
	backend := NewBackend(sessionConn, inhibitor, logger)
	if err := backend.Start(ctx); err != nil {
		return err
	}
	defer backend.Close()

	logger.Info("portal inhibit backend ready", "bus_name", PortalBusName)
	<-ctx.Done()
	logger.Info("shutting down portal inhibit backend")
	return nil
}

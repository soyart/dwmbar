package wifi

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	v2 "dwmbar/v2"

	"github.com/godbus/dbus/v5"
)

const refreshDefault time.Duration = 45 * time.Second // TODO: config

// New returns a new [v2.Watch] [v2.Provider] for wifi.
//
// The first argument is used by sessions to guarantee up-to-date wifi status up to that value in seconds
// This combines poller and watcher into one, replacing the 2 wifi threads on v1 main
func New(refresh time.Duration, args Args) v2.Provider {
	if refresh <= 0 {
		refresh = refreshDefault
	}
	switch args.Backend {
	case BackendIwd:
		return v2.Watch(sessionIwd(refresh))

	case BackendNetworkManager:
		return v2.Watch(sessionNetworkManager(refresh))

	case BackendAuto, "":
		return v2.Watch(sessionAuto(refresh))
	}
	return v2.ProviderError(
		fmt.Errorf("unknown wifi backend: '%s'", args.Backend),
	)
}

func sessionIwd(interval time.Duration) func(context.Context, v2.Emit) error {
	return func(ctx context.Context, emit v2.Emit) error {
		bus, err := dbus.ConnectSystemBus()
		if err != nil {
			return fmt.Errorf("iwd session dbus connection error: %w", err)
		}
		defer bus.Close()
		err = subscribeIwd(bus)
		if err != nil {
			return fmt.Errorf("iwd session dbus subscribe error: %w", err)
		}

		signals := make(chan *dbus.Signal, 10)
		bus.Signal(signals)
		emit(getWifiIwdWithConn(bus)) // Send initial state

		for {
			select {
			case <-ctx.Done():
				return nil

			case <-time.After(interval):
				// re-read after some seconds without any signal: catches a daemon that went down
				emit(getWifiIwdWithConn(bus))

			case sig, ok := <-signals:
				if !ok {
					return errors.New("iwd dbus signals closed")
				}
				if len(sig.Body) < 1 {
					continue
				}
				ifaceName, ok := sig.Body[0].(string)
				if ok && (ifaceName == "net.connman.iwd.Station" ||
					ifaceName == "net.connman.iwd.Network") {
					emit(getWifiIwdWithConn(bus))
				}
			}
		}
	}
}

func sessionNetworkManager(interval time.Duration) func(context.Context, v2.Emit) error {
	return func(ctx context.Context, emit v2.Emit) error {
		bus, err := dbus.ConnectSystemBus()
		if err != nil {
			return fmt.Errorf("NetworkManager session dbus connection error: %w", err)
		}
		defer bus.Close()
		err = subscribeNetworkManager(bus)
		if err != nil {
			return fmt.Errorf("NetworkManager session dbus subscribe error: %w", err)
		}

		signals := make(chan *dbus.Signal, 10)
		bus.Signal(signals)
		emit(getWifiNetworkManagerWithConn(bus)) // Send initial state

		for {
			select {
			case <-ctx.Done():
				return nil

			case <-time.After(interval):
				// re-read after some seconds without any signal: catches a daemon that went down
				emit(getWifiNetworkManagerWithConn(bus))

			case sig, ok := <-signals:
				if !ok {
					return errors.New("NetworkManager dbus signals closed")
				}
				// Send initial state
				if len(sig.Body) < 1 {
					continue
				}
				ifaceName, ok := sig.Body[0].(string)
				if ok && (strings.Contains(ifaceName, "Device") ||
					strings.Contains(ifaceName, "AccessPoint") ||
					strings.Contains(ifaceName, "Connection")) {
					emit(getWifiNetworkManagerWithConn(bus))
				}
			}
		}
	}
}

func sessionAuto(interval time.Duration) func(context.Context, v2.Emit) error {
	return func(ctx context.Context, emit v2.Emit) error {
		backend, err := runningBackend()
		if err != nil {
			return err
		}
		switch backend {
		case BackendIwd:
			return sessionIwd(interval)(ctx, emit)

		case BackendNetworkManager:
			return sessionNetworkManager(interval)(ctx, emit)
		}
		return fmt.Errorf("unknown wifi auto backend: '%s'", backend)
	}
}

func runningBackend() (string, error) {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return "", fmt.Errorf("wifi auto dbus connection error: %w", err)
	}
	defer bus.Close()
	for _, b := range []struct{ backend, service string }{
		{BackendIwd, "net.connman.iwd"},
		{BackendNetworkManager, "org.freedesktop.NetworkManager"},
	} {
		var running bool
		err := bus.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, b.service).Store(&running)
		if err == nil && running {
			return b.backend, nil
		}
	}
	return "", fmt.Errorf("wifi auto: neither iwd nor NetworkManager is running")
}

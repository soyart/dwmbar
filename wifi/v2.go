package wifi

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"dwmbar/engine/v2"

	"github.com/godbus/dbus/v5"
)

const refreshDefault time.Duration = 45 * time.Second

func propsIwd() map[string][]string {
	return map[string][]string{
		"net.connman.iwd.Station": {"State", "ConnectedNetwork"},
		"net.connman.iwd.Device":  {"Name"},
		"net.connman.iwd.Network": {"Name"},
	}
}

func propsNetworkManager() map[string][]string {
	return map[string][]string{
		"org.freedesktop.NetworkManager":                 {"Devices"},
		"org.freedesktop.NetworkManager.Device":          {"Interface", "State"},
		"org.freedesktop.NetworkManager.Device.Wireless": {"ActiveAccessPoint"},
	}
}

// New returns a new [engine.Watch] [engine.Provider] for wifi.
//
// The first argument is used by sessions to guarantee up-to-date wifi status up to that value in seconds
// This combines poller and watcher into one, replacing the 2 wifi threads on v1 main
func New(refresh time.Duration, args Args) engine.Provider {
	if refresh <= 0 {
		refresh = refreshDefault
	}
	switch args.Backend {
	case BackendIwd:
		return engine.Watch(sessionIwd(refresh))

	case BackendNetworkManager:
		return engine.Watch(sessionNetworkManager(refresh))

	case BackendAuto, "":
		return engine.Watch(sessionAuto(refresh))
	}
	return engine.ProviderError(
		fmt.Errorf("unknown wifi backend: '%s'", args.Backend),
	)
}

func sessionIwd(interval time.Duration) func(context.Context, engine.Emit) error {
	return func(ctx context.Context, emit engine.Emit) error {
		bus, err := dbus.ConnectSystemBus()
		if err != nil {
			return fmt.Errorf("iwd session dbus connection error: %w", err)
		}
		defer bus.Close()
		err = subscribeProps(bus, "/net/connman/iwd", propsIwd())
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
				if propsChanged(sig, propsIwd()) {
					emit(getWifiIwdWithConn(bus))
				}
			}
		}
	}
}

func sessionNetworkManager(interval time.Duration) func(context.Context, engine.Emit) error {
	return func(ctx context.Context, emit engine.Emit) error {
		bus, err := dbus.ConnectSystemBus()
		if err != nil {
			return fmt.Errorf("NetworkManager session dbus connection error: %w", err)
		}
		defer bus.Close()
		err = subscribeProps(bus, "/org/freedesktop/NetworkManager", propsNetworkManager())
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
				if propsChanged(sig, propsNetworkManager()) {
					emit(getWifiNetworkManagerWithConn(bus))
				}
			}
		}
	}
}

func sessionAuto(interval time.Duration) func(context.Context, engine.Emit) error {
	return func(ctx context.Context, emit engine.Emit) error {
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

// subscribeProps adds one match rule per interface in props, so the bus
// only sends PropertiesChanged signals for those interfaces under path.
func subscribeProps(conn *dbus.Conn, path dbus.ObjectPath, props map[string][]string) error {
	for iface := range props {
		err := conn.AddMatchSignal(
			dbus.WithMatchInterface("org.freedesktop.DBus.Properties"),
			dbus.WithMatchMember("PropertiesChanged"),
			dbus.WithMatchPathNamespace(path),
			dbus.WithMatchArg(0, iface),
		)
		if err != nil {
			return err
		}
	}
	return nil
}

// propsChanged reports whether sig changes or invalidates a property
// listed in props. A PropertiesChanged body is
// (interface string, changed map[string]Variant, invalidated []string).
func propsChanged(sig *dbus.Signal, props map[string][]string) bool {
	if len(sig.Body) < 3 {
		return false
	}
	iface, _ := sig.Body[0].(string)
	changed, _ := sig.Body[1].(map[string]dbus.Variant)
	invalidated, _ := sig.Body[2].([]string)
	for _, prop := range props[iface] {
		if _, ok := changed[prop]; ok || slices.Contains(invalidated, prop) {
			return true
		}
	}
	return false
}

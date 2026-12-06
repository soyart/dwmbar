package wifi

import (
	"context"
	"fmt"
	"strings"

	v2 "dwmbar/v2"

	"github.com/godbus/dbus/v5"
)

func New(args Args) v2.Provider {
	switch args.Backend {
	case BackendIwd:
		return v2.Watch(sessionIwd)

	case BackendNetworkManager:
		return v2.Watch(sessionNetworkManager)

	case BackendAuto, "":
		return v2.ProviderError(fmt.Errorf("not supported yet"))
	}

	return v2.ProviderError(
		fmt.Errorf("unknown wifi backend: '%s'", args.Backend),
	)
}

func sessionIwd(ctx context.Context, emit v2.Emit) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("iwd session dbus connection error: %w", err)
	}
	defer func() {
		err := bus.Close()
		if err != nil {
			emit(nil, fmt.Errorf("iwd dbus close error: %w", err))
		}
	}()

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

		case sig, ok := <-signals:
			if !ok {
				return nil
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

func sessionNetworkManager(ctx context.Context, emit v2.Emit) error {
	bus, err := dbus.ConnectSystemBus()
	if err != nil {
		return fmt.Errorf("NetworkManager session dbus connection error: %w", err)
	}
	err = subscribeNetworkManager(bus)
	if err != nil {
		return fmt.Errorf("NetworkManager session dbus subscribe error: %w", err)
	}
	defer func() {
		err := bus.Close()
		if err != nil {
			emit(nil, fmt.Errorf("NetworkManager dbus close error: %w", err))
		}
	}()

	signals := make(chan *dbus.Signal, 10)
	bus.Signal(signals)
	emit(getWifiNetworkManagerWithConn(bus)) // Send initial state

	for {
		select {
		case <-ctx.Done():
			return nil

		case sig, ok := <-signals:
			if !ok {
				return nil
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

package wifi

import (
	"context"
	"errors"
	"fmt"

	v2 "dwmbar/v2"

	"github.com/godbus/dbus/v5"
)

func New(args Args) v2.Provider {
	switch args.Backend {
	case BackendIwd:
		return v2.Watch(sessionIwd)

	case BackendNetworkManager:
		return v2.ProviderError(
			errors.New("not implemented"),
		)

	case BackendWifiAuto, "":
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
	err = subscribeIwd(bus)
	if err != nil {
		return fmt.Errorf("iwd session dbus subscribe error: %w", err)
	}

	signals := make(chan *dbus.Signal, 10)
	bus.Signal(signals)

	// Send initial state
	emit(getWifiIwdWithConn(bus))

	// Pure signal handling - no ticker
	for sig := range signals {
		if len(sig.Body) < 1 {
			continue
		}
		ifaceName, ok := sig.Body[0].(string)
		if ok && (ifaceName == "net.connman.iwd.Station" ||
			ifaceName == "net.connman.iwd.Network") {
			emit(getWifiIwdWithConn(bus))
		}
	}
	return nil
}

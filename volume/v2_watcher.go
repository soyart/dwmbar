package volume

// Event-driven volume: sessions for [v2.Watch], one per backend.
// Each keeps one connection open and re-reads the default sink's volume
// only when the server says something changed.

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"os"
	"strconv"
	"time"

	v2 "dwmbar/engine/v2"
	"dwmbar/volume/internal/pipewire"

	"github.com/godbus/dbus/v5"
	"github.com/jfreymuth/pulse/proto"
)

// volumeFromPulse turns PulseAudio volumes, already cubic like pactl shows them, into a volume.
func volumeFromPulse(channels proto.ChannelVolumes, muted bool) (volume, error) {
	if len(channels) == 0 {
		return volume{}, errors.New("sink has no channels")
	}
	return volume{percent: channels.Avg().Norm() * 100, muted: muted}, nil
}

// PipeWire native socket

func sessionPipewireSocket(ctx context.Context, emit v2.Emit) error {
	return pipewire.WatchDefaultSink(ctx, func(s pipewire.Sink, err error) {
		// PipeWire volumes are linear; wpctl and pavucontrol show them cubic.
		emit(volume{percent: math.Cbrt(s.Volume) * 100, muted: s.Muted}, err)
	})
}

// PulseAudio D-Bus

const (
	pulseCorePath         = "/org/pulseaudio/core1"
	pulseCore             = "org.PulseAudio.Core1"
	pulseDevice           = "org.PulseAudio.Core1.Device"
	pulseFallbackUpdated  = pulseCore + ".FallbackSinkUpdated"
	pulseFallbackUnset    = pulseCore + ".FallbackSinkUnset"
	pulseVolumeUpdated    = pulseDevice + ".VolumeUpdated"
	pulseMuteUpdated      = pulseDevice + ".MuteUpdated"
	pulseBusName          = "org.PulseAudio1"
	pulseServerLookupPath = "/org/pulseaudio/server_lookup1"
)

func sessionPulseDBus(refresh time.Duration) func(context.Context, v2.Emit) error {
	return func(ctx context.Context, emit v2.Emit) error {
		conn, err := dialPulseDBus()
		if err != nil {
			return fmt.Errorf("pulseaudio dbus: %w", err)
		}
		defer conn.Close()

		// A peer connection has no bus daemon, so no match rules:
		// the server sends only the signals we ask for. Empty objects: all objects.
		for _, s := range []string{pulseFallbackUpdated, pulseFallbackUnset, pulseVolumeUpdated, pulseMuteUpdated} {
			err := pulseObject(conn, pulseCorePath).Call(pulseCore+".ListenForSignal", 0, s, []dbus.ObjectPath{}).Err
			if err != nil {
				return fmt.Errorf("pulseaudio dbus listen %s: %w", s, err)
			}
		}
		signals := make(chan *dbus.Signal, 10)
		conn.Signal(signals)

		for {
			v, sink, err := getVolumePulseDBus(conn)
			emit(v, err)
		wait: // until something that may change the default sink's volume
			for {
				select {
				case <-ctx.Done():
					return nil
				case <-time.After(refresh):
					break wait
				case sig, ok := <-signals:
					if !ok {
						return errors.New("pulseaudio dbus: connection closed")
					}
					switch sig.Name {
					case pulseFallbackUpdated, pulseFallbackUnset:
						break wait
					case pulseVolumeUpdated, pulseMuteUpdated:
						if sig.Path == sink { // not another sink, or a source
							break wait
						}
					}
				}
			}
		}
	}
}

// dialPulseDBus asks the session bus where PulseAudio's D-Bus server is,
// then opens a peer connection to it.
func dialPulseDBus() (*dbus.Conn, error) {
	bus, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil, fmt.Errorf("session bus: %w", err)
	}
	var addr string
	err = bus.Object(pulseBusName, pulseServerLookupPath).
		StoreProperty("org.PulseAudio.ServerLookup1.Address", &addr)
	bus.Close()
	if err != nil {
		return nil, fmt.Errorf("server address (is module-dbus-protocol loaded?): %w", err)
	}

	conn, err := dbus.Dial(addr)
	if err != nil {
		return nil, fmt.Errorf("dial %s: %w", addr, err)
	}
	if err := conn.Auth(nil); err != nil {
		conn.Close()
		return nil, fmt.Errorf("auth %s: %w", addr, err)
	}
	return conn, nil
}

// pulseObject is an object on PulseAudio's peer connection. The peer ignores the
// destination, but godbus always sends one, and libdbus drops the connection on an empty one.
func pulseObject(conn *dbus.Conn, path dbus.ObjectPath) dbus.BusObject {
	return conn.Object(pulseBusName, path)
}

// getVolumePulseDBus reads the fallback (default) sink's volume, and returns
// the sink's path so signals from other devices can be skipped.
func getVolumePulseDBus(conn *dbus.Conn) (volume, dbus.ObjectPath, error) {
	var sink dbus.ObjectPath
	err := pulseObject(conn, pulseCorePath).StoreProperty(pulseCore+".FallbackSink", &sink)
	if err != nil {
		return volume{}, "", fmt.Errorf("pulseaudio dbus fallback sink: %w", err)
	}
	obj := pulseObject(conn, sink)
	var channels proto.ChannelVolumes
	if err := obj.StoreProperty(pulseDevice+".Volume", &channels); err != nil {
		return volume{}, sink, fmt.Errorf("pulseaudio dbus volume: %w", err)
	}
	var muted bool
	if err := obj.StoreProperty(pulseDevice+".Mute", &muted); err != nil {
		return volume{}, sink, fmt.Errorf("pulseaudio dbus mute: %w", err)
	}
	v, err := volumeFromPulse(channels, muted)
	return v, sink, err
}

// PulseAudio native socket

func sessionPulseSocket(refresh time.Duration) func(context.Context, v2.Emit) error {
	return func(ctx context.Context, emit v2.Emit) error {
		c, conn, err := connectPulse()
		if err != nil {
			return err
		}
		defer conn.Close()

		// Callback runs on the library's read loop. It must not call c.Request
		// (the reply would never be read), so it only signals.
		changed := make(chan struct{}, 1)
		closed := make(chan struct{})
		c.Callback = func(msg any) {
			switch msg := msg.(type) {
			case *proto.SubscribeEvent:
				// Any sink event (volume, mute, added, removed),
				// or a server event (default sink switched).
				switch msg.Event.GetFacility() {
				case proto.EventSink, proto.EventServer:
					select {
					case changed <- struct{}{}:
					default: // a re-read is already pending
					}
				}
			case *proto.ConnectionClosed: // sent once, on EOF
				close(closed)
			}
		}
		err = c.Request(&proto.Subscribe{
			Mask: proto.SubscriptionMaskSink | proto.SubscriptionMaskServer,
		}, nil)
		if err != nil {
			return fmt.Errorf("pulse subscribe: %w", err)
		}

		for {
			v, err := getVolumePulseSocket(c)
			var serverErr proto.Error
			if err != nil && !errors.As(err, &serverErr) {
				return err // broken connection or timeout, not an error reply
			}
			emit(v, err)

			select {
			case <-ctx.Done():
				return nil
			case <-changed:
			case <-time.After(refresh): // a request on a dead connection fails: reconnect
			case <-closed:
				return errors.New("pulse: connection closed")
			}
		}
	}
}

func connectPulse() (*proto.Client, net.Conn, error) {
	c, conn, err := proto.Connect("") // "": $PULSE_SERVER, or the default socket
	if err != nil {
		return nil, nil, fmt.Errorf("pulse connect: %w", err)
	}
	err = c.Request(&proto.SetClientName{
		Props: proto.PropList{
			"application.name":           proto.PropListString("dwmbar"),
			"application.process.id":     proto.PropListString(strconv.Itoa(os.Getpid())),
			"application.process.binary": proto.PropListString("dwmbar"),
		},
	}, &proto.SetClientNameReply{})
	if err != nil {
		conn.Close()
		return nil, nil, fmt.Errorf("pulse set client name: %w", err)
	}
	return c, conn, nil
}

func getVolumePulseSocket(c *proto.Client) (volume, error) {
	var sink proto.GetSinkInfoReply
	// No index and no name: the default sink
	err := c.Request(&proto.GetSinkInfo{SinkIndex: proto.Undefined}, &sink)
	if err != nil {
		return volume{}, fmt.Errorf("pulse default sink info: %w", err)
	}
	return volumeFromPulse(sink.ChannelVolumes, sink.Mute)
}

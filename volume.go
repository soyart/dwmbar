package main

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/jfreymuth/pulse/proto"
)

const (
	// backendPulseAudio talks the PulseAudio native protocol over its UNIX
	// socket ($XDG_RUNTIME_DIR/pulse/native). This works with both PulseAudio
	// and PipeWire's pulse compatibility server (pipewire-pulse).
	// It is event-driven: the volume is only re-read when a sink or the
	// default sink changes.
	backendPulseAudio = "pulseaudio"
	// backendPipewire polls `wpctl get-volume` at the configured interval.
	backendPipewire = "pipewire"
	// backendVolumeAuto uses backendPulseAudio if its socket is reachable at
	// startup, otherwise falls back to backendPipewire.
	backendVolumeAuto = "auto"
)

// pulseHeartbeat is how often the pulse watcher re-reads the volume even
// without events. It catches dead connections that the protocol library does
// not report (it only reports clean EOFs), and any missed events.
const pulseHeartbeat = 30 * time.Second

type volume struct {
	percent float64
	muted   bool
}

type argsVolume struct {
	Backend string
}

func (v volume) String() string {
	if v.muted {
		return fmt.Sprintf("vol: %.0f%% [MUTED]", v.percent)
	}
	return fmt.Sprintf("vol: %.0f%%", v.percent)
}

// watchVolume returns the event-driven volume watcher for args,
// or nil if the volume should be polled with [pollVolume] instead.
func watchVolume(args argsVolume) watcher[volume] {
	switch args.Backend {
	case backendPipewire:
		return nil
	case backendPulseAudio:
		return watchVolumePulse
	}
	// Auto: use the pulse socket if it is reachable now.
	_, conn, err := connectPulse()
	if err != nil {
		return nil
	}
	conn.Close()
	return watchVolumePulse
}

// pollVolume returns the polling volume backend (wpctl).
func pollVolume(argsVolume) poller[volume] {
	return getVolumeWpctlV2
}

// watchVolumePulse keeps one connection to the pulse server and sends a new
// volume whenever the server reports a sink or server change. On connection
// loss it reports the error and reconnects with backoff.
func watchVolumePulse(ch chan<- result[volume]) {
	const (
		minBackoff = 1 * time.Second
		maxBackoff = 30 * time.Second
	)
	backoff := minBackoff
	for {
		connected, err := pulseSession(ch, pulseHeartbeat)
		if connected {
			backoff = minBackoff
		}
		ch <- result[volume]{err: err}
		time.Sleep(backoff)
		backoff = min(backoff*2, maxBackoff)
	}
}

// pulseSession runs one connection until it fails. It reports whether the
// connection was established, and why it ended.
func pulseSession(ch chan<- result[volume], heartbeat time.Duration) (bool, error) {
	c, conn, err := connectPulse()
	if err != nil {
		return false, err
	}
	defer conn.Close()

	// Callback runs on the library's read loop: it must not call c.Request
	// (the reply would never be read), so it only signals.
	changed := make(chan struct{}, 1)
	closed := make(chan struct{})
	c.Callback = func(msg any) {
		switch msg := msg.(type) {
		case *proto.SubscribeEvent:
			if isVolumeEvent(msg.Event) {
				select {
				case changed <- struct{}{}:
				default: // a refresh is already pending
				}
			}
		case *proto.ConnectionClosed:
			close(closed)
		}
	}

	err = c.Request(&proto.Subscribe{
		Mask: proto.SubscriptionMaskSink | proto.SubscriptionMaskServer,
	}, nil)
	if err != nil {
		return true, fmt.Errorf("pulse subscribe: %w", err)
	}

	ticker := time.NewTicker(heartbeat)
	defer ticker.Stop()
	for {
		v, err := getVolumePulse(c)
		if err != nil && !isPulseServerError(err) {
			// Transport failure: drop this connection and reconnect.
			return true, err
		}
		ch <- result[volume]{value: v, err: err}

		select {
		case <-changed:
		case <-ticker.C:
		case <-closed:
			return true, errors.New("pulse: connection closed")
		}
	}
}

func connectPulse() (*proto.Client, net.Conn, error) {
	c, conn, err := proto.Connect("")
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

// getVolumePulse reads the default sink's volume over an open connection.
func getVolumePulse(c *proto.Client) (volume, error) {
	var server proto.GetServerInfoReply
	if err := c.Request(&proto.GetServerInfo{}, &server); err != nil {
		return volume{}, fmt.Errorf("pulse server info: %w", err)
	}
	var sink proto.GetSinkInfoReply
	err := c.Request(&proto.GetSinkInfo{
		SinkIndex: proto.Undefined,
		SinkName:  server.DefaultSinkName,
	}, &sink)
	if err != nil {
		return volume{}, fmt.Errorf("pulse sink info '%s': %w", server.DefaultSinkName, err)
	}
	return volumeFromPulse(sink.ChannelVolumes, sink.Mute)
}

// pulseVolumeNorm is PA_VOLUME_NORM, the raw volume for 100%.
const pulseVolumeNorm = 0x10000

func volumeFromPulse(channels proto.ChannelVolumes, muted bool) (volume, error) {
	if len(channels) == 0 {
		return volume{}, errors.New("pulse: sink has no channels")
	}
	return volume{
		percent: float64(channels.Avg()) / pulseVolumeNorm * 100,
		muted:   muted,
	}, nil
}

// isVolumeEvent reports whether a subscription event may change the default
// sink's volume: any sink event (volume, mute, added, removed), or a server
// event (default sink switched).
func isVolumeEvent(ev proto.SubscriptionEventType) bool {
	switch ev.GetFacility() {
	case proto.EventSink, proto.EventServer:
		return true
	}
	return false
}

// isPulseServerError reports whether err is an error reply from the server
// (e.g. no such sink), as opposed to a broken connection or timeout.
func isPulseServerError(err error) bool {
	var perr proto.Error
	return errors.As(err, &perr)
}

func getVolumeWpctlV2() (volume, error) {
	// Example: "Volume: 0.50" or "Volume: 0.50 [MUTED]"
	out, err := exec.Command("wpctl", "get-volume", "@DEFAULT_SINK@").Output()
	if err != nil {
		return volume{}, err
	}
	output := strings.TrimSpace(string(out))
	parts := strings.Fields(output)
	if len(parts) < 2 {
		return volume{}, fmt.Errorf("unexpected len(parts) of %d, expecting <2", len(parts))
	}

	volumeStr := parts[1]
	muted := len(parts) >= 3 && parts[2] == "[MUTED]"
	percent, err := strconv.ParseFloat(volumeStr, 64)
	if err != nil {
		return volume{}, fmt.Errorf("failed to parse volumeStr '%s'", volumeStr)
	}
	return volume{
		percent: percent * 100,
		muted:   muted,
	}, nil
}

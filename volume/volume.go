package volume

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"dwmbar/engine/v1"

	"github.com/godbus/dbus/v5"
)

const (
	BackendPulseAudio = "pulseaudio"
	BackendPipewire   = "pipewire"

	// Event-driven backends, see v2_watcher.go

	// PulseAudio's own D-Bus API (module-dbus-protocol). PulseAudio only:
	// pipewire-pulse has no D-Bus API.
	BackendPulseAudioDBus = "pulseaudio-dbus"
	// PulseAudio native protocol over its UNIX socket. Works with PulseAudio
	// and with PipeWire's pulse server (pipewire-pulse).
	BackendPulseAudioSocket = "pulseaudio-socket"
	// PipeWire native protocol over its UNIX socket.
	BackendPipewireSocket = "pipewire-socket"
)

type volume struct {
	percent float64
	muted   bool
}

type Args struct {
	Backend string `json:"backend"`
}

func (v volume) String() string {
	if v.muted {
		return fmt.Sprintf("vol: %.0f%% [MUTED]", v.percent)
	}
	return fmt.Sprintf("vol: %.0f%%", v.percent)
}

func NewGetter(args Args) engine.Getter {
	switch args.Backend {
	case BackendPulseAudio:
		return getVolumePulseDBusV2
	case BackendPipewire:
		return getVolumeWpctlV2
	}
	return pollVolumeOpportunistic
}

func pollVolumeOpportunistic() (fmt.Stringer, error) {
	result, err := getVolumePulseDBusV2()
	if err == nil {
		return result, nil
	}
	return getVolumeWpctlV2()
}

func getVolumePulseDBusV2() (fmt.Stringer, error) {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return volume{}, fmt.Errorf("session bus: %w", err)
	}
	defer conn.Close()

	pulseaudio := conn.Object("org.PulseAudio1", "/org/pulseaudio/core1")
	var sinkPath dbus.ObjectPath
	err = pulseaudio.Call(
		"org.freedesktop.DBus.Properties.Get", 0,
		"org.PulseAudio.Core1", "FallbackSink").
		Store(&sinkPath)
	if err != nil {
		return volume{}, fmt.Errorf("get sink: %w", err)
	}

	sinkObj := conn.Object("org.PulseAudio1", sinkPath)

	var volumes []uint32
	err = sinkObj.Call("org.freedesktop.DBus.Properties.Get", 0,
		"org.PulseAudio.Core1.Device", "Volume").Store(&volumes)
	if err != nil {
		return volume{}, fmt.Errorf("get volume: %w", err)
	}

	var muted bool
	err = sinkObj.Call("org.freedesktop.DBus.Properties.Get", 0,
		"org.PulseAudio.Core1.Device", "Mute").Store(&muted)
	if err != nil {
		return volume{}, fmt.Errorf("get mute: %w", err)
	}

	if len(volumes) == 0 {
		return volume{}, fmt.Errorf("no channels")
	}

	// PA volume: 0-65536 (100% = 65536)
	avgVolume := uint32(0)
	for _, v := range volumes {
		avgVolume += v
	}
	avgVolume /= uint32(len(volumes))
	percent := float64(avgVolume) / 65536.0

	return volume{
		percent: percent,
		muted:   muted,
	}, nil
}

func getVolumeWpctlV2() (fmt.Stringer, error) {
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

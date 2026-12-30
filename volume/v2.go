package volume

import (
	"fmt"
	"time"

	"dwmbar/engine/v2"
)

// refreshDefault is the PulseAudio watchers' heartbeat when interval is not set:
// they re-read the volume after this long without any event.
const refreshDefault = 30 * time.Second

// New returns the volume provider for args.Backend. Polling backends read every interval.
// Watching backends (see v2_watcher.go) read on change. The PulseAudio ones also re-read
// after interval without any change; pipewire-socket has no heartbeat.
func New(interval time.Duration, args Args) engine.Provider {
	refresh := interval // PulseAudio watchers only: Poll has its own default
	if refresh <= 0 {
		refresh = refreshDefault
	}
	switch args.Backend {
	case BackendPulseAudioSocket, "": // Default
		return engine.Watch(sessionPulseSocket(refresh))

	case BackendPulseAudioDBus:
		return engine.Watch(sessionPulseDBus(refresh))

	case BackendPipewireSocket:
		return engine.Watch(sessionPipewireSocket)

	case BackendPulseAudio:
		return engine.Poll(refresh, getVolumePulseDBusV2)

	case BackendPipewire:
		return engine.Poll(refresh, getVolumeWpctlV2)

	}
	return engine.ProviderError(fmt.Errorf("unknown audio volume backend: `%s`", args.Backend))
}

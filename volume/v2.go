package volume

import (
	"fmt"
	"time"

	"dwmbar/v2"
)

// New returns the volume provider for args.Backend. Polling backends read every interval;
// watching backends (see v2_watcher.go) read on change, and after interval without any change.
func New(interval time.Duration, args Args) dwmbar.Provider {
	refresh := interval
	if refresh <= 0 {
		refresh = refreshDefault
	}
	switch args.Backend {
	case BackendPulseAudio:
		return dwmbar.Poll(interval, getVolumePulseDBusV2)
	case BackendPipewire, "":
		return dwmbar.Poll(interval, getVolumeWpctlV2)

	case BackendPulseAudioDBus:
		return dwmbar.Watch(sessionPulseDBus(refresh))
	case BackendPulseAudioSocket:
		return dwmbar.Watch(sessionPulseSocket(refresh))
	case BackendPipewireSocket:
		return dwmbar.Watch(sessionPipewireSocket)
	}
	return dwmbar.ProviderError(fmt.Errorf("unknown audio volume backend: `%s`", args.Backend))
}

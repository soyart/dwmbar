package volume

import (
	"fmt"
	"time"

	"dwmbar/v2"
)

func New(interval time.Duration, args Args) dwmbar.Provider { // TODO: Use dwmbar.Watch instead
	switch args.Backend {
	case BackendPulseAudio:
		return dwmbar.Poll(interval, getVolumePulseDBusV2)
	case BackendPipewire, "":
		return dwmbar.Poll(interval, getVolumeWpctlV2)
	}
	return dwmbar.ProviderError(fmt.Errorf("unknown audio volume backend: `%s`", args.Backend))
}

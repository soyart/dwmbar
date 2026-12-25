package clock

import (
	"time"

	"dwmbar/engine/v2"
)

// New returns a new clock poller
func New(interval time.Duration, args Args) engine.Provider {
	return engine.Poll(interval, NewGetter(args))
}

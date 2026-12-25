package temperatures

import (
	"time"

	"dwmbar/engine/v2"
)

func New(interval time.Duration, args Args) engine.Provider {
	return engine.Poll(interval, NewGetter(args))
}

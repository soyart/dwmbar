package temperatures

import (
	"time"

	v2 "dwmbar/v2"
)

func New(interval time.Duration, args Args) v2.Provider {
	return v2.Poll(interval, NewGetter(args))
}

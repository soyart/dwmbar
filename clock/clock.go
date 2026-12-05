package clock

import (
	"fmt"
	"time"

	"dwmbar"
	v2 "dwmbar/v2"
)

const LayoutDefault = "Monday, Jan 02 > 15:04"

type clock struct {
	now    time.Time
	layout string
}

type Args struct {
	Layout string `json:"layout"`
}

func (c clock) String() string {
	return c.now.Format(c.layout)
}

// New returns a new clock poller
func New(interval time.Duration, args Args) v2.Provider {
	return v2.Poll(interval, NewGetter(args))
}

func NewGetter(args Args) dwmbar.Getter {
	layout := args.Layout
	if layout == "" {
		layout = LayoutDefault
	}
	return func() (fmt.Stringer, error) {
		return clock{
			layout: layout,
			now:    time.Now(),
		}, nil
	}
}

package clock

import (
	"fmt"
	"time"

	"dwmbar/engine/v1"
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

func NewGetter(args Args) engine.Getter {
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

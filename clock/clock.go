package clock

import (
	"time"

	"dwmbar"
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

func NewGetter(args Args) dwmbar.Getter[clock] {
	layout := args.Layout
	if layout == "" {
		layout = LayoutDefault
	}
	return func() (clock, error) {
		return clock{
			layout: layout,
			now:    time.Now(),
		}, nil
	}
}

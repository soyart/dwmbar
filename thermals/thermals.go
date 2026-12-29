// Package thermals provides merged provider for fans and temperatures,
// so that they're polled and emitted together
package thermals

import (
	"time"

	"dwmbar"
	"dwmbar/engine/v2"
	"dwmbar/fans"
	"dwmbar/temperatures"
)

type Ordering int

const (
	OrderingTempsFirst Ordering = iota
	OrderingTempsLast
)

type Args struct {
	Ordering     Ordering          `json:"ordering"`
	Temperatures temperatures.Args `json:"temperatures"`
	Fans         fans.Args         `json:"fans"`
}

func New(interval time.Duration, a Args) engine.Provider {
	if a.Ordering == OrderingTempsLast {
		return engine.Poll(interval, dwmbar.MergeGettersConcurrent(" ",
			dwmbar.GetterKind{
				Kind:   dwmbar.KindFans,
				Getter: fans.NewGetter(a.Fans),
			},
			dwmbar.GetterKind{
				Kind:   dwmbar.KindTemperatures,
				Getter: temperatures.NewGetter(a.Temperatures),
			},
		))
	}
	// Default ordering
	return engine.Poll(interval, dwmbar.MergeGettersConcurrent(" ",
		dwmbar.GetterKind{
			Kind:   dwmbar.KindTemperatures,
			Getter: temperatures.NewGetter(a.Temperatures),
		},
		dwmbar.GetterKind{
			Kind:   dwmbar.KindFans,
			Getter: fans.NewGetter(a.Fans),
		},
	))
}

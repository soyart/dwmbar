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
	Ordering Ordering `json:"ordering"`
}

func New(
	interval time.Duration,
	arg Args,
	argTemps temperatures.Args,
	argFans fans.Args,
) engine.Provider {
	if arg.Ordering == OrderingTempsLast {
		return engine.Poll(interval, dwmbar.MergeGettersConcurrent(" ",
			dwmbar.GetterKind{
				Kind:   dwmbar.KindFans,
				Getter: fans.NewGetter(argFans),
			},
			dwmbar.GetterKind{
				Kind:   dwmbar.KindTemperatures,
				Getter: temperatures.NewGetter(argTemps),
			},
		))
	}
	// Default ordering
	return engine.Poll(interval, dwmbar.MergeGettersConcurrent(" ",
		dwmbar.GetterKind{
			Kind:   dwmbar.KindTemperatures,
			Getter: temperatures.NewGetter(argTemps),
		},
		dwmbar.GetterKind{
			Kind:   dwmbar.KindFans,
			Getter: fans.NewGetter(argFans),
		},
	))
}

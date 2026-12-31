// Package thermals provides merged provider for fans and temperatures,
// so that they're polled and emitted together
package thermals

import (
	"context"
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

func New(interval time.Duration, arg Args, argTemps temperatures.Args, argFans fans.Args) engine.Provider {
	return func(ctx context.Context, emit engine.Emit) {
		engine.Poll(interval, NewGetter(ctx, arg, argTemps, argFans))(ctx, emit)
	}
}

// NewGetter returns a merged getter, which may keep sensor files open until ctx is done
func NewGetter(ctx context.Context, arg Args, argTemps temperatures.Args, argFans fans.Args) dwmbar.Getter {
	if arg.Ordering == OrderingTempsLast {
		return dwmbar.MergeGettersConcurrent(" ",
			dwmbar.GetterKind{
				Kind:   dwmbar.KindFans,
				Getter: fans.NewGetter(ctx, argFans),
			},
			dwmbar.GetterKind{
				Kind:   dwmbar.KindTemperatures,
				Getter: temperatures.NewGetter(ctx, argTemps),
			},
		)
	}
	// Default = temps first
	return dwmbar.MergeGettersConcurrent(" ",
		dwmbar.GetterKind{
			Kind:   dwmbar.KindTemperatures,
			Getter: temperatures.NewGetter(ctx, argTemps),
		},
		dwmbar.GetterKind{
			Kind:   dwmbar.KindFans,
			Getter: fans.NewGetter(ctx, argFans),
		},
	)
}

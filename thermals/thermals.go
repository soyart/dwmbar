package thermals

import (
	"time"

	"dwmbar"
	"dwmbar/engine/v2"
	"dwmbar/fans"
	"dwmbar/temperatures"
)

const (
	tempsFirst = iota
	tempsLast
)

type Args struct {
	Order        int
	Temperatures temperatures.Args `json:"temperatures"`
	Fans         fans.Args         `json:"fans"`
}

func New(interval time.Duration, a Args) engine.Provider {
	if a.Order == tempsLast {
		return engine.Poll(interval, dwmbar.MergeGetters(" ",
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

	// Default tempsFirst
	return engine.Poll(interval, dwmbar.MergeGetters(" ",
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

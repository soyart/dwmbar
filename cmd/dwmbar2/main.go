// Experimental next-generation status bar powered by v2 implementations
//
// Classic version still in /cmd/dwmbar

package main

import (
	"context"
	"fmt"
	"os"

	v1 "dwmbar"
	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	"dwmbar/fans"
	"dwmbar/temperatures"
	v2 "dwmbar/v2"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err.Error())
	}
	conf, err := config.NewDefaultConfig(home)
	if err != nil {
		panic(err.Error())
	}
	ctx := context.Background()
	run(ctx, conf)
}

func run(ctx context.Context, c config.Config) {
	displays := c.DisplayOrder()
	_ = displays
	v2.Run(ctx, os.Stdout, v2.Layout{}, nil)
}

func provider(k v1.Kind, c config.Config) v2.Provider {
	switch k {
	case v1.KindVolume:
		// TODO

	case v1.KindWifi:
		// TODO

	case v1.KindClock:
		return clock.New(
			c.Clock.Interval.Duration(),
			c.Clock.Settings,
		)

	case v1.KindFans:
		return fans.New(
			c.Fans.Interval.Duration(),
			c.Fans.Settings,
		)

	case v1.KindBattery:
		return battery.New(
			c.Battery.Interval.Duration(),
			c.Battery.Settings,
		)

	case v1.KindBrightness:
		return brightness.New(
			c.Brightness.Interval.Duration(),
			c.Brightness.Settings,
		)

	case v1.KindTemperatures:
		return temperatures.New(
			c.Temperatures.Interval.Duration(),
			c.Temperatures.Settings,
		)
	}

	panic("unknown provider: " + fmt.Sprintf("%d", k))
}

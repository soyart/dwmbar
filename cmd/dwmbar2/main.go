// Experimental next-generation status bar powered by v2 implementations
//
// Classic version still in /cmd/dwmbar

package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"dwmbar"
	v2 "dwmbar/v2"

	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/volume"
	"dwmbar/wifi"
)

func main() {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()
	run(ctx)
}

func run(ctx context.Context) {
	var wg sync.WaitGroup
	layouts := make(chan v2.Layout, 1) // 1: never blocks
	wg.Go(func() {
		watchConfig(ctx, layouts)
	})
	v2.Run(ctx, os.Stdout, layouts)
	wg.Wait()
}

func layout(c config.Config) v2.Layout {
	displays := c.DisplayOrder()
	slots := make([]v2.Slot, len(displays))
	for i, k := range displays {
		slots[i] = v2.Slot{
			Kind:     k,
			Provider: provider(k, c),
		}
	}
	return v2.Layout{
		Title: c.Title,
		Slots: slots,
	}
}

// watchConfig sends the first layout from the config file as it is now,
// then a new layout whenever the file's bytes change, until ctx is done.
// It closes layouts when it returns, which stops reloads in [v2.Run].
func watchConfig(ctx context.Context, layouts chan<- v2.Layout) {
	defer close(layouts)

	configPath, err := config.Path()
	if err != nil {
		layouts <- layout(config.NewFromJSON(nil)) // defaults, and no reloads
		return
	}

	last, _ := os.ReadFile(configPath)
	conf := config.NewFromJSON(last)
	layouts <- layout(conf)
	if conf.AutoReload.Duration() == 0 {
		return
	}

	const maxErrs = 5
	errCount := 0 // After maxErrs attempts, give up
	tick := time.Tick(conf.AutoReload.Duration())
	for {
		select {
		case <-tick:
		case <-ctx.Done():
			return
		}

		data, err := os.ReadFile(configPath)
		if err != nil {
			errCount++
			if errCount < maxErrs {
				continue
			}
			return
		}

		errCount = 0
		if bytes.Equal(last, data) {
			continue
		}
		last = data
		select {
		case layouts <- layout(config.NewFromJSON(last)):
		case <-ctx.Done(): // Run has stopped reading
			return
		}
	}
}

func provider(k dwmbar.Kind, c config.Config) v2.Provider {
	switch k {
	case dwmbar.KindVolume:
		return volume.New(
			c.Volume.Interval.Duration(),
			c.Volume.Settings,
		)
	case dwmbar.KindWifi:
		return wifi.New(
			c.Wifi.Interval.Duration(),
			c.Wifi.Settings,
		)
	case dwmbar.KindClock:
		return clock.New(
			c.Clock.Interval.Duration(),
			c.Clock.Settings,
		)
	case dwmbar.KindFans:
		return fans.New(
			c.Fans.Interval.Duration(),
			c.Fans.Settings,
		)
	case dwmbar.KindBattery:
		return battery.New(
			c.Battery.Interval.Duration(),
			c.Battery.Settings,
		)
	case dwmbar.KindBrightness:
		return brightness.New(
			c.Brightness.Interval.Duration(),
			c.Brightness.Settings,
		)
	case dwmbar.KindTemperatures:
		return temperatures.New(
			c.Temperatures.Interval.Duration(),
			c.Temperatures.Settings,
		)
	}
	panic("unknown provider: " + fmt.Sprintf("%d", k))
}

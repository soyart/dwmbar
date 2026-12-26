// Experimental next-generation status bar powered by v2 implementations
//
// Classic version still default in /cmd/dwmbar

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
	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	"dwmbar/engine/v2"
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
	reload := make(chan engine.Layout, 1) // 1: never blocks
	wg.Go(func() {
		watchReloadConfig(ctx, reload)
	})
	engine.Run(ctx, os.Stdout, reload)
	wg.Wait()
}

func load(c config.Config) engine.Layout {
	displays := c.DisplayOrder()
	slots := make([]engine.Slot, len(displays))
	for i, k := range displays {
		slots[i] = engine.Slot{
			Kind:     k,
			Provider: provider(k, c),
		}
	}
	return engine.Layout{
		Title: c.Title,
		Slots: slots,
	}
}

// watchReloadConfig sends the first layout from the config file as it is now,
// then a new layout whenever the file's bytes change, until ctx is done.
// It closes layouts when it returns, which stops reloads in [engine.Run].
func watchReloadConfig(ctx context.Context, reload chan<- engine.Layout) {
	defer close(reload)

	configPath, err := config.Path()
	if err != nil {
		reload <- load(config.NewFromJSON(nil)) // defaults, and no reloads
		return
	}

	last, _ := os.ReadFile(configPath)
	conf := config.NewFromJSON(last)
	reload <- load(conf)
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
		case reload <- load(config.NewFromJSON(last)):
		case <-ctx.Done(): // Run has stopped reading
			return
		}
	}
}

func provider(k dwmbar.Kind, c config.Config) engine.Provider {
	switch k {
	case dwmbar.KindVolume:
		return volume.New(
			c.Volume.IntervalDuration(),
			c.Volume.Settings,
		)
	case dwmbar.KindWifi:
		return wifi.New(
			c.Wifi.IntervalDuration(),
			c.Wifi.Settings,
		)
	case dwmbar.KindClock:
		return clock.New(
			c.Clock.IntervalDuration(),
			c.Clock.Settings,
		)
	case dwmbar.KindFans:
		return fans.New(
			c.Fans.IntervalDuration(),
			c.Fans.Settings,
		)
	case dwmbar.KindBattery:
		return battery.New(
			c.Battery.IntervalDuration(),
			c.Battery.Settings,
		)
	case dwmbar.KindBrightness:
		return brightness.New(
			c.Brightness.IntervalDuration(),
			c.Brightness.Settings,
		)
	case dwmbar.KindTemperatures:
		return temperatures.New(
			c.Temperatures.IntervalDuration(),
			c.Temperatures.Settings,
		)
	}
	panic("unknown provider: " + fmt.Sprintf("%d", k))
}

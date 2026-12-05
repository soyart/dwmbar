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

	const maxErrs = 5 // After maxErrs attempts, give up
	configPath, err := config.DefaultConfigPath()
	if err != nil {
		layouts <- layout(config.NewDefaultConfigFromJSON(nil)) // defaults, and no reloads
		return
	}

	// last is what the running layout was built from, so the first tick
	// only reloads if the file really changed. A missing file gives nil:
	// defaults now, and a reload once the file appears.
	last, _ := os.ReadFile(configPath)
	layouts <- layout(config.NewDefaultConfigFromJSON(last))

	errCount := 0
	tick := time.Tick(20 * time.Second)
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick:
		}
		data, err := os.ReadFile(configPath)
		if err != nil {
			errCount++
			if errCount < maxErrs {
				continue
			}
			return
		}
		if bytes.Equal(last, data) {
			continue
		}
		last = data
		conf := config.NewDefaultConfigFromJSON(last)
		select {
		case layouts <- layout(conf):
		case <-ctx.Done(): // Run has stopped reading
			return
		}
	}
}

func provider(k v1.Kind, c config.Config) v2.Provider {
	switch k {
	case v1.KindVolume:
		return func(ctx context.Context, emit v2.Emit) {
			notImpl(ctx, k, emit)
		}

	case v1.KindWifi:
		return func(ctx context.Context, emit v2.Emit) {
			notImpl(ctx, k, emit)
		}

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

func notImpl(ctx context.Context, k v1.Kind, emit v2.Emit) {
	emit(nil, fmt.Errorf("kind %d:%s not impl yet", k, k.String()))
	<-ctx.Done()
}

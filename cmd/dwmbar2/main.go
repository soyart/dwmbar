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
	conf, err := config.NewDefaultConfig()
	if err != nil {
		panic(err.Error())
	}
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)
	defer stop()
	run(ctx, conf)
}

func run(ctx context.Context, c config.Config) {
	var wg sync.WaitGroup
	reloads := make(chan v2.Layout, 1)
	wg.Go(func() {
		watchConfig(reloads)
	})
	v2.Run(ctx, os.Stdout, layout(c), reloads)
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

func watchConfig(reloads chan<- v2.Layout) {
	const maxErrs = 5 // After maxErrs attempts, give up and close the channel
	configPath, err := config.DefaultConfigPath()
	if err != nil {
		close(reloads)
		return
	}

	last := []byte{}
	errCount := 0
	ticker := time.NewTicker(time.Second * 20)
	for range ticker.C {
		data, err := os.ReadFile(configPath)
		if err != nil {
			errCount++
			if errCount < maxErrs {
				continue
			}
			close(reloads)
			return
		}
		if bytes.Equal(last, data) {
			continue
		}
		last = data
		conf := config.NewDefaultConfigFromJSON(last)
		reloads <- layout(conf)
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

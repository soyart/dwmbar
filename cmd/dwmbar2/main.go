// Experimental next-generation status bar powered by v2 implementations
//
// Classic version still default in /cmd/dwmbar

package main

import (
	"bytes"
	"context"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	"dwmbar/config"
	"dwmbar/engine/v2"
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
	layouts := make(chan engine.Layout, 1) // 1: never blocks
	wg.Go(func() {
		watchConfig(ctx, layouts)
	})
	engine.Run(ctx, os.Stdout, layouts)
	wg.Wait()
}

func layout(c config.Config) engine.Layout {
	displays := c.DisplayOrder()
	slots := make([]engine.Slot, len(displays))
	for i, k := range displays {
		slots[i] = engine.Slot{
			Kind:     k,
			Provider: c.Provider(k),
		}
	}
	return engine.Layout{
		Title: c.Title,
		Slots: slots,
	}
}

// watchConfig sends the first layout from the config file as it is now,
// then a new layout whenever the file's bytes change, until ctx is done.
// It closes layouts when it returns, which stops reloads in [engine.Run].
func watchConfig(ctx context.Context, layouts chan<- engine.Layout) {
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

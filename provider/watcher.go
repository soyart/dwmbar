package provider

import (
	"context"
	"fmt"
	"sync"
	"time"

	"dwmbar/config"

	"dwmbar"
)

type WatcherV2[C comparable, T fmt.Stringer] struct {
	sync.RWMutex
	watcherConfig      C
	watcherFactory     FactoryWatcher[C, T]
	reloadGetterConfig func(config.Config) C
}

type FactoryWatcher[C comparable, T fmt.Stringer] func(C) dwmbar.WatcherV2[T]

func (w *WatcherV2[C, T]) Reload(config config.Config) {
	w.Lock()
	defer w.Unlock()
	w.watcherConfig = w.reloadGetterConfig(config)
}

func (w *WatcherV2[C, T]) Start(k dwmbar.Kind, c chan<- dwmbar.Field) {
	ctxConfig, cancelConfig := context.WithCancel(context.Background())
	watch := w.watcherFactory(w.watcherConfig)

	// Watch conf changes and manage `watch` lifecycle
	conf := w.watcherConfig
	go func() {
		for {
			time.Sleep(time.Second * 10)
			if w.watcherConfig == conf {
				continue
			}
			cancelConfig()
		}
	}()

	// Start and restart watching
	updates := make(chan dwmbar.Result[T], 1)
	go func() {
		watch(ctxConfig, updates)
		for range ctxConfig.Done() {
			ctxConfig, cancelConfig = context.WithCancel(context.Background())
			watch = w.watcherFactory(w.watcherConfig)
			watch(ctxConfig, updates)
		}
	}()

	// Send current watcher's results to c
	var last string
	for r := range updates {
		if r.Err != nil {
			c <- dwmbar.Field{
				Kind: k,
				Err:  r.Err,
			}
			last = r.Err.Error()
			continue
		}
		s := r.Value.String()
		if s != last {
			c <- dwmbar.Field{
				Kind:  k,
				Value: r.Value,
			}
			last = s
		}
	}
}

// Package dwmbar provides v2 implementation of the bar, with reload in mind
package dwmbar

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"

	v1 "dwmbar"
)

// Emit is how data flows into the bar.
// It should be able to call Emit from any goroutine.
type Emit func(fmt.Stringer, error)

// Provider is an abstraction of each field's "value" provider
// We require that Provider return cleanly on ctx cancelation,
// otherwise [Run] will freeze until the canceled provider returns.
type Provider func(ctx context.Context, emit Emit)

// Slot describes each field's [v1.Kind] and its [Provider]
// It represents both data and behavior of the field
type Slot struct {
	Kind     v1.Kind
	Provider Provider
}

// Layout represent the whole bar in 1 lifecycle.
// A configuration produces a Layout.
// Different configurations lead to different Layout
//
// It is replacement of [v1.Bar]
type Layout struct {
	Title string
	Slots []Slot
}

// Run is the run engine of the bar.
// It keeps receiving new [Layout]s on each config reload
func Run(ctx context.Context, w io.Writer, first Layout, layouts <-chan Layout) {
	// The first l
	l := first
	wg := sync.WaitGroup{}

	// Each iteration = new bar (ie reload config => new layouts)
	for {
		updates := make(chan v1.Field)
		gen, cancel := context.WithCancel(ctx)
		// Launch new providers for this layout
		for _, s := range l.Slots {
			wg.Go(func() {
				s.Provider(gen, func(v fmt.Stringer, err error) {
					select {
					case updates <- v1.Field{Kind: s.Kind, Value: v, Err: err}:
					case <-gen.Done():
					}
				})
			})
		}

		last := ""
		barValues := make(map[v1.Kind]v1.Field)
	show: // Listen to changes and reload. If this loop breaks >> reload
		for {
			var b strings.Builder
			b.WriteString(l.Title)
			for _, s := range l.Slots {
				b.WriteString(" | ")
				b.WriteString(barValues[s.Kind].String()) // zero Field: "initializing ..."
			}
			b.WriteByte('\n')
			if line := b.String(); line != last {
				io.WriteString(w, line)
				last = line
			}

			select {
			case field := <-updates:
				barValues[field.Kind] = field

			case <-ctx.Done():
				break show

			case next, ok := <-layouts:
				if !ok { // Config watcher closes the channels
					layouts = nil // Stop receiving config reloads
					continue      // Run this config until app is killed
				}
				l = next
				break show
			}
		}

		cancel()  // Cancel the providers
		wg.Wait() // Wait until all providers returned

		// App exiting
		if err := ctx.Err(); err != nil {
			return
		}
	}
}

// Poll turns getter into a Provider
func Poll(interval time.Duration, getter func() (fmt.Stringer, error)) Provider {
	if interval <= 0 {
		interval = time.Second * 5
	}
	return func(ctx context.Context, emit Emit) {
		ticker := time.NewTicker(interval)
		for {
			emit(getter())
			select {
			case <-ticker.C:
			case <-ctx.Done():
				return
			}
		}
	}
}

// Watch turns a session into a Provider.
// A "session" is similar to Provider in its signature, but it returns an error too.
// A "session" is an instance of some long-running connection, e.g. DBus listener,
// that exits whenever ctx is canceled or when they had errors.
func Watch(session func(ctx context.Context, emit Emit) error) Provider {
	const delay = time.Second * 5
	return func(ctx context.Context, emit Emit) {
		for { // Each iteration is a new connection
			err := session(ctx, emit)

			// Check if ctx's been canceled
			if ctx.Err() != nil {
				return
			}
			// If ctx's not canceled, then errors happened inside session
			// Emit this error to bar
			emit(nil, err)

			select {
			case <-time.After(delay):
			case <-ctx.Done():
				return
			}
		}
	}
}

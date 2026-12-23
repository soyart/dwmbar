// Package dwmbar provides v2 implementation of the bar, with live reload in mind
// It's more opinionated compared to v1, and provides its own [Run] function.
package dwmbar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"dwmbar"
)

// Provider is an abstraction of each "value" provider
// We require that Provider return cleanly on ctx cancelation,
// otherwise [Run] will freeze until the canceled provider returns.
type Provider func(ctx context.Context, emit Emit)

// Emit is how a [Provider] sends values and errors to the bar.
// Implementations must be safe to call from multiple goroutines.
type Emit func(fmt.Stringer, error)

// Slot describes each field's [dwmbar.Kind] and its [Provider]
type Slot struct {
	Kind     dwmbar.Kind
	Provider Provider
}

// Layout represent the whole bar in 1 lifecycle.
// A configuration produces a Layout.
// Different configurations lead to different Layouts
//
// It's conceptual equivalence of v1's Bar
type Layout struct {
	Title string
	Slots []Slot
}

// Run is the run engine of the v2 bar implementation: [Layout].
// Run spawns [Provider] from each [Slot] in goroutines
// and repeatedly updates and prints the bar as new values come.
//
// The first [Layout] received from layouts starts the bar. Each one after it is a reload:
// the current layout's providers are canceled and stopped, then the new layout's start.
//
// Closing layouts stops reloads and keeps the current layout running;
// if it is closed before any layout arrives, Run returns.
// If ctx is done, Run cancels the providers and returns cleanly
func Run(ctx context.Context, w io.Writer, layouts <-chan Layout) {
	var l Layout
	select {
	case <-ctx.Done():
		return

	case first, ok := <-layouts:
		if !ok {
			return // closed before any layout: nothing to show
		}
		l = first
	}

	for { // Each iteration = new bar (ie reload config => new layouts)
		slotTexts := make([]string, len(l.Slots)) // what each field shows now
		updates := make(chan struct {
			idx  int
			text string
		}) // Used to update texts

		var wg sync.WaitGroup
		gen, genCancel := context.WithCancel(ctx)
		for i, s := range l.Slots {
			placeholder := dwmbar.Field{Kind: s.Kind}.String() // "<kind>: ..."
			slotTexts[i] = placeholder

			// Launch new providers for this layout
			//
			// The [Emit] func sent to s.Provider only ever sends data if it's changed.
			wg.Go(func() {
				var mu sync.Mutex
				last := placeholder
				s.Provider(gen, func(v fmt.Stringer, err error) {
					text := dwmbar.Field{Kind: s.Kind, Value: v, Err: err}.String()
					mu.Lock()
					defer mu.Unlock()
					if text == last {
						return
					}
					last = text

					select {
					case <-gen.Done():
					case updates <- struct {
						idx  int
						text string
					}{
						idx:  i,
						text: text,
					}:
					}
				})
			})
		}

	show:
		// Render from texts
		//
		// Listen to changes via updates and reload.
		// If the field update stringifies to the same string, we ignore this update.
		// If this loop breaks (`break show`) >> shutdown due to ctx canceled or reload
		for {
			line := bytes.NewBufferString(l.Title)
			for i := range l.Slots {
				line.WriteString(" | ")
				line.WriteString(slotTexts[i])
			}
			line.WriteByte('\n')
			w.Write(line.Bytes())

			select {
			case u := <-updates:
				slotTexts[u.idx] = u.text

			case <-ctx.Done():
				break show

			case next, ok := <-layouts:
				if !ok { // layouts chan closed, keep current layouts
					layouts = nil // Stop receiving config reloads
					continue      // Run this config until ctx is done
				}
				l = next
				break show
			}
		}

		genCancel() // Cancel the providers
		wg.Wait()   // Wait until all providers returned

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
		tick := time.Tick(interval)
		for {
			emit(getter())
			select {
			case <-tick:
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
	return func(ctx context.Context, emit Emit) {
		for { // Each iteration is a new connection
			err := session(ctx, emit)

			// Check if ctx's been canceled (e.g. app killed or reload config)
			if ctx.Err() != nil {
				return
			}

			// If ctx's not canceled, then session returned on its own accord, maybe due to some unrecoverable errors
			// Emit this error to bar
			if err == nil {
				err = errors.New("session stopped") // session returns nil error (stopped connection), but did not have error msg
			}
			emit(nil, err)

			select {
			case <-time.After(time.Second * 5):
			case <-ctx.Done():
				return
			}
		}
	}
}

func ProviderError(err error) Provider {
	if err == nil {
		panic("fatal: providerError called with no value")
	}
	return func(ctx context.Context, emit Emit) {
		emit(nil, err)
	}
}

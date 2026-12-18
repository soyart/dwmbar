// Package dwmbar provides v2 implementation of the bar, with reload in mind
package dwmbar

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	v1 "dwmbar"
)

// Emit is how a [Provider] sends values and errors to the bar.
// Implementations must be safe to call from multiple goroutines.
type Emit func(fmt.Stringer, error)

// Provider is an abstraction of each field's "value" provider
// We require that Provider return cleanly on ctx cancelation,
// otherwise [Run] will freeze until the canceled provider returns.
type Provider func(ctx context.Context, emit Emit)

// Slot describes each field's [v1.Kind] and its [Provider]
// If [v1.Bar] has [v1.Field], then [Layout] has Slot.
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

// Run is the run engine of the bar, a [Layout].
// Run spawns [Provider] from each [Slot] in goroutines
// and repeatedly updates and prints the bar as new values come.
//
// The first [Layout] received from layouts starts the bar. Each one after it is a reload:
// the current layout's providers are canceled and stopped, then the new layout's start.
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

	wg := sync.WaitGroup{}
	for { // Each iteration = new bar (ie reload config => new layouts)
		updates := make(chan v1.Field)
		texts := make(map[v1.Kind]string) // what each field shows now
		gen, cancel := context.WithCancel(ctx)
		for i := range l.Slots {
			s := &l.Slots[i]
			texts[s.Kind] = v1.Field{Kind: s.Kind}.String() // "<kind>: null"
			// Launch new providers for this layout
			wg.Go(func() {
				s.Provider(gen, func(v fmt.Stringer, err error) {
					select {
					case updates <- v1.Field{Kind: s.Kind, Value: v, Err: err}:
					case <-gen.Done():
					}
				})
			})
		}

	show:
		// Listen to changes via updates and reload.
		// If the field update stringifies to the same string, we ignore this update.
		// If this loop breaks (`break show`) >> shutdown due to ctx canceled or reload
		for {
			select {
			case <-ctx.Done():
				break show

			case next, ok := <-layouts:
				if !ok { // layouts chan closed, keep current layouts
					layouts = nil // Stop receiving config reloads
					continue      // Run this config until ctx is done
				}
				l = next
				break show

			case f := <-updates:
				text := f.String()
				if text == texts[f.Kind] {
					continue
				}
				texts[f.Kind] = text
			}

			line := bytes.NewBufferString(l.Title)
			for _, s := range l.Slots {
				line.WriteString(" | ")
				line.WriteString(texts[s.Kind])
			}
			line.WriteByte('\n')
			w.Write(line.Bytes())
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
		last := ""
		tick := time.Tick(interval)
		for {
			text := ""
			v, err := getter()
			switch {
			case err != nil:
				text = err.Error()
			case v != nil:
				text = v.String()
			}

			if text != last {
				emit(v, err)
				last = text
			}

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
	const delay = time.Second * 5
	return func(ctx context.Context, emit Emit) {
		last := ""
		for { // Each iteration is a new connection
			err := session(ctx, func(v fmt.Stringer, emitErr error) {
				text := ""
				switch {
				case emitErr != nil:
					text = emitErr.Error()
				case v != nil:
					text = v.String()
				}
				if text != last {
					emit(v, emitErr)
					last = text
				}
			})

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
			last = err.Error()

			select {
			case <-time.After(delay):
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

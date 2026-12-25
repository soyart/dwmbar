// Package engine provides bar building blocks without the bar implementation itself.
// It's more simple compared to v2, which has live reload, its own Run function, and other constructs.
// v1 implementation just provides you with [Poll] and [Live], and users must provide their own run engine.
package engine

import (
	"fmt"
	"strings"
	"time"

	"dwmbar"
)

// Bar defines the status Bar current states
type Bar struct {
	Title  string
	Values States
}

type States []dwmbar.Field // actual values display

// Getter is any simple function that returns a stringer.
// The function is called at interval by [Poll].
type Getter func() (fmt.Stringer, error)

// Watcher is a function that sends live updates to a channel.
// The Watcher owns its lifecycle and sends [Result] updates.
//
// Unlike [Getter], watchers subscribe to and react to external events (e.g., D-Bus signals).
type Watcher func(chan<- Result)

// Result is used to match [Getter] return value to Watcher data stream
type Result struct {
	Value fmt.Stringer
	Err   error
}

func (s States) Update(data dwmbar.Field) {
	for i := range s {
		if data.Kind == s[i].Kind {
			s[i] = data
			return
		}
	}
}

func Init(display []dwmbar.Kind) States {
	s := make([]dwmbar.Field, len(display))
	for i := range s {
		s[i].Kind = display[i]
	}
	return s
}

func (b Bar) String() string {
	var s strings.Builder
	s.WriteString(b.Title)
	for _, f := range b.Values {
		s.WriteString(" | ")
		s.WriteString(f.String())
	}
	s.WriteByte('\n')
	return s.String()
}

// Poll uses getter to Poll T at some interval, then wraps T
// with [field] and sends the field through channel c
func Poll(
	k dwmbar.Kind,
	c chan<- dwmbar.Field,
	g Getter,
	interval time.Duration,
) {
	if interval == 0 {
		interval = 1 * time.Second
	}

	var last string
	for {
		result, err := g()
		if err != nil {
			c <- dwmbar.Field{
				Kind: k,
				Err:  err,
			}
			last = err.Error()
			time.Sleep(interval)
			continue
		}
		s := result.String()
		if s != last {
			c <- dwmbar.Field{
				Kind:  k,
				Value: result,
			}
			last = s
		}
		time.Sleep(interval)
	}
}

// Live runs a watcher and forwards its results to the main status channel.
// The watcher only knows about its own type T, not [Kind] or [Field].
// Deduplication is handled here, same as [Poll].
func Live(
	k dwmbar.Kind,
	c chan<- dwmbar.Field,
	w Watcher,
) {
	updates := make(chan Result, 1)
	go w(updates)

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

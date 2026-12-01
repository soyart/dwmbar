package bar

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Kind is our enum for field types
type Kind int

const (
	KindClock Kind = iota + 1
	KindVolume
	KindFans
	KindBattery
	KindBrightness
	KindTemperatures
	KindWifi
)

// Field represents a state, identified by kind, and has a value and an error.
// Field is displayed as value.String() or err.Error() if err is not nil.
type Field struct {
	Kind  Kind
	Value fmt.Stringer
	Err   error
}

type States []Field // actual values display

// Bar defines the status Bar current states
type Bar struct {
	Title  string
	Values States
}

// Kinds returns all supported Kinds in display order (matching bar.String)
func Kinds() [7]Kind {
	return [7]Kind{
		KindVolume,
		KindBrightness,
		KindFans,
		KindTemperatures,
		KindWifi,
		KindBattery,
		KindClock,
	}
}

func (k Kind) String() string {
	switch k {
	case KindClock:
		return "time"
	case KindVolume:
		return "volume"
	case KindFans:
		return "fans"
	case KindBattery:
		return "battery"
	case KindBrightness:
		return "brightness"
	case KindTemperatures:
		return "temperature"
	case KindWifi:
		return "wifi"
	}
	panic("uncaught kind=" + fmt.Sprintf("%d", k))
}

// String returns the display string representation of f
func (f Field) String() string {
	if f.Kind == 0 {
		empty := Field{}
		if f != empty {
			err := fmt.Errorf("unexpected kind==0 from non-empty field: value=%v, err=%v", f.Value, f.Err)
			panic(err.Error())
		}
		return "initializing ..."
	}
	if f.Err != nil {
		return fmt.Sprintf("%s: %s", f.Kind.String(), f.Err.Error())
	}
	if f.Value == nil {
		return fmt.Sprintf("%s: null", f.Kind.String())
	}
	return f.Value.String()
}

func (s States) Set(data Field) {
	for i := range s {
		if data.Kind == s[i].Kind {
			s[i] = data
			return
		}
	}
}

func NewStates(display []Kind) States {
	s := make([]Field, len(display))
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

// Poller is any simple function that returns a stringer.
// The function is called at interval by [poll].
//
// The return value is mapped to string via its method T.String,
// and the string is used as display value in our status bar.
type Poller[T fmt.Stringer] func() (T, error)

// Watcher is a function that sends live updates to a channel.
// The Watcher owns its lifecycle and sends result[T] updates.
// Unlike pollers, watchers react to external events (e.g., D-Bus signals).
type Watcher[T fmt.Stringer] func(chan<- Result[T])

type Result[T any] struct {
	Value T
	Err   error
}

// Poll uses poller p to Poll T at some interval, then wraps T
// with [field] and sends the field through channel c
func Poll[T fmt.Stringer](
	k Kind,
	c chan<- Field,
	p Poller[T],
	interval time.Duration,
) {
	if interval == 0 {
		interval = 1 * time.Second
	}

	var last string
	for {
		result, err := p()
		if err != nil {
			c <- Field{
				Kind: k,
				Err:  err,
			}
			last = err.Error()
			time.Sleep(interval)
			continue
		}
		s := result.String()
		if s != last {
			c <- Field{
				Kind:  k,
				Value: result,
			}
			last = s
		}
		time.Sleep(interval)
	}
}

// Live runs a watcher and forwards its results to the main status channel.
// The watcher only knows about its own type T, not kind or [field].
// Deduplication is handled here, same as poll.
func Live[T fmt.Stringer](
	k Kind,
	c chan<- Field,
	w Watcher[T],
) {
	updates := make(chan Result[T], 1)
	go w(updates)

	var last string
	for r := range updates {
		if r.Err != nil {
			c <- Field{
				Kind: k,
				Err:  r.Err,
			}
			last = r.Err.Error()
			continue
		}
		s := r.Value.String()
		if s != last {
			c <- Field{
				Kind:  k,
				Value: r.Value,
			}
			last = s
		}
	}
}

func UsernameAtHost() string {
	if len(os.Args) > 1 && os.Args[1] != "" {
		return os.Args[1]
	}
	user := os.Getenv("USER")
	if user == "" {
		user = "unknown"
	}
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	return fmt.Sprintf("%s@%s", user, host)
}

func ReadFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func FindFirstMatch(pattern string) string {
	matches, err := filepath.Glob(pattern)
	if err != nil || len(matches) == 0 {
		return ""
	}
	return matches[0]
}

func FindAllMatches(pattern string) []string {
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil
	}
	return matches
}

func kindFromString(s string) Kind {
	for _, k := range Kinds() {
		if s == k.String() {
			return k
		}
	}
	panic("unknown kind string: " + s)
}

func KindsFromStrings(names []string) []Kind {
	result := make([]Kind, len(names))
	for i := range names {
		result[i] = kindFromString(names[i])
	}
	return result
}

func KindStrings(kinds []Kind) []string {
	results := make([]string, len(kinds))
	for i := range kinds {
		results[i] = kinds[i].String()
	}
	return results
}

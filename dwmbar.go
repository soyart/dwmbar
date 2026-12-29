package dwmbar

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	KindThermals
	KindWifi
)

const (
	TextInit = "..."
)

// Field represents a state, identified by kind, and has a value and an error.
// Field is displayed as Value.String() or err.Error() if Err is not nil.
type Field struct {
	Kind  Kind
	Value fmt.Stringer
	Err   error
}

// Kinds returns all supported Kinds in display order (matching bar.String)
func Kinds() [8]Kind {
	return [8]Kind{
		KindVolume,
		KindBrightness,
		KindFans,
		KindTemperatures,
		KindWifi,
		KindBattery,
		KindClock,
		KindThermals,
	}
}

func KindsDefault() [7]Kind {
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
	case KindThermals:
		return "thermals"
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
		return TextInit
	}
	if f.Value == nil && f.Err == nil {
		return fmt.Sprintf("%s: %s", f.Kind.String(), TextInit)
	}
	if f.Err != nil {
		return fmt.Sprintf("%s: %s", f.Kind.String(), f.Err.Error())
	}
	return f.Value.String()
}

func FieldText(k Kind, v fmt.Stringer, err error) string {
	return Field{Kind: k, Value: v, Err: err}.String()
}

// Merge provides [fmt.Stringer] implementation that simply just appends Fields,
// delimited by [Merge.Delim]
type Merge struct {
	Delim  string
	Fields []Field
}

func (m Merge) String() string {
	s := new(strings.Builder)
	for i, f := range m.Fields {
		if i != 0 {
			s.WriteString(m.Delim)
		}
		s.WriteString(f.String())
	}
	return s.String()
}

func MergeFields(delim string, fields ...Field) Merge {
	return Merge{
		Delim:  delim,
		Fields: fields,
	}
}

// Getter is any simple function that returns a stringer.
// The function is called at interval by [Poll].
type Getter func() (fmt.Stringer, error)

type GetterKind struct {
	Kind
	Getter
}

// MergeGetters returns a new Getter that calls
// all of getters and return a [Merge] result.
func MergeGetters(delim string, getters ...GetterKind) Getter {
	return func() (fmt.Stringer, error) {
		fields := make([]Field, len(getters))
		for i := range getters {
			v, err := getters[i].Getter()
			fields[i] = Field{
				Kind:  getters[i].Kind,
				Value: v,
				Err:   err,
			}
		}
		return Merge{Delim: delim, Fields: fields}, nil
	}
}

// MergeGettersConcurrent returns a new Getter that calls
// all of getters concurrently and return a [Merge] result.
func MergeGettersConcurrent(delim string, getters ...GetterKind) Getter {
	return func() (fmt.Stringer, error) {
		fields := make([]Field, len(getters))
		var wg sync.WaitGroup
		for i := range getters {
			wg.Go(func() {
				v, err := getters[i].Getter()
				fields[i] = Field{
					Kind:  getters[i].Kind,
					Value: v,
					Err:   err,
				}
			})
		}
		wg.Wait()
		return Merge{Delim: delim, Fields: fields}, nil
	}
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

func kindFromString(s string) Kind {
	for _, k := range Kinds() {
		if s == k.String() {
			return k
		}
	}
	panic("unknown kind string: " + s)
}

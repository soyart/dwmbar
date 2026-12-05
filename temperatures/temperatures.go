package temperatures

import (
	"bytes"
	"fmt"
	"strconv"
	"time"

	"dwmbar"
	v2 "dwmbar/v2"
)

type temperature struct {
	temps []int
	merge bool
}

type Args struct {
	Cache bool `json:"cache"`
	Merge bool `json:"merge"` // Merge multiple CPU temps into an average
}

func (f temperature) String() string {
	if len(f.temps) == 0 {
		return "null"
	}
	if f.merge {
		avg := float64(0)
		for i := range f.temps {
			avg += float64(f.temps[i])
		}
		avg /= float64(len(f.temps))
		return fmt.Sprintf("temps(avg): %.2f°C", avg)
	}

	s := new(bytes.Buffer)
	s.WriteString("temps:")
	// Try to make it compact for multi-core machines
	for i, temp := range f.temps {
		fmt.Fprintf(s, " cpus[%d]:%d", i, temp)
	}
	return s.String()
}

func New(interval time.Duration, args Args) v2.Provider {
	return v2.Poll(interval, NewGetter(args))
}

func NewGetter(args Args) dwmbar.Getter {
	const pattern = "/sys/class/hwmon/hwmon*/temp*_input"
	if args.Cache {
		paths := dwmbar.FindAllMatches(pattern)
		return func() (fmt.Stringer, error) {
			return getTemperatures(paths, args.Merge)
		}
	}
	return func() (fmt.Stringer, error) {
		paths := dwmbar.FindAllMatches(pattern)
		return getTemperatures(paths, args.Merge)
	}
}

func getTemperatures(paths []string, merge bool) (temperature, error) {
	temps := make([]int, 0, len(paths))
	for _, tempFile := range paths {
		state := dwmbar.ReadFile(tempFile)
		if state == "" {
			continue
		}
		millidegrees, err := strconv.Atoi(state)
		if err != nil {
			return temperature{}, fmt.Errorf("failed to parse temp '%s': %w", state, err)
		}
		if millidegrees > 0 {
			temps = append(temps, millidegrees/1000)
		}
	}
	return temperature{temps: temps, merge: merge}, nil
}

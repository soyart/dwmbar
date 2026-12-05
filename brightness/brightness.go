package brightness

import (
	"fmt"
	"path/filepath"
	"strconv"
	"time"

	"dwmbar"
	v2 "dwmbar/v2"
)

type brightness struct {
	value uint
	max   uint
}

type Args struct {
	Cache bool `json:"cache"`
}

func (b brightness) String() string {
	return fmt.Sprintf("bright: %.0f%%", float64(b.value)/float64(b.max)*100.0)
}

func New(interval time.Duration, args Args) v2.Provider {
	return v2.Poll(interval, NewGetter(args))
}

func NewGetter(args Args) dwmbar.Getter {
	const pattern = "/sys/class/backlight/*"
	if args.Cache {
		path := dwmbar.FindFirstMatch(pattern)
		return func() (fmt.Stringer, error) {
			return getBrightness(path)
		}
	}
	return func() (fmt.Stringer, error) {
		path := dwmbar.FindFirstMatch(pattern)
		return getBrightness(path)
	}
}

func getBrightness(path string) (brightness, error) {
	if path == "" {
		return brightness{}, fmt.Errorf("empty brightness path")
	}
	valueState := dwmbar.ReadFile(filepath.Join(path, "brightness"))
	if valueState == "" {
		return brightness{}, fmt.Errorf("valueState is empty")
	}
	maxState := dwmbar.ReadFile(filepath.Join(path, "max_brightness"))
	if maxState == "" {
		return brightness{}, fmt.Errorf("maxState is empty")
	}
	value, err := strconv.ParseUint(valueState, 10, 64)
	if err != nil {
		return brightness{}, fmt.Errorf("failed to parse valueState uint from '%s': %w", valueState, err)
	}
	max, err := strconv.ParseUint(maxState, 10, 64)
	if err != nil {
		return brightness{}, fmt.Errorf("failed to parse maxState uint from '%s': %w", valueState, err)
	}
	return brightness{
		value: uint(value),
		max:   uint(max),
	}, nil
}

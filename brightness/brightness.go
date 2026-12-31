package brightness

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"

	"dwmbar"
)

const DefaultPath = "/sys/class/backlight/*"

type brightness struct {
	value uint
	max   uint
}

type Args struct {
	Cache bool   `json:"cache"`
	Path  string `json:"path,omitempty"`
}

func (b brightness) String() string {
	return fmt.Sprintf("bright: %.0f%%", float64(b.value)/float64(b.max)*100.0)
}

// NewGetter returns a getter for the first backlight.
// If args.Cache is true, it keeps the backlight's files open until ctx is done.
func NewGetter(ctx context.Context, args Args) dwmbar.Getter {
	if len(args.Path) == 0 {
		args.Path = DefaultPath
	}
	if args.Cache {
		path := dwmbar.FindFirstMatch(args.Path)
		if path == "" {
			return getterNoPath
		}
		valueFile := dwmbar.NewFileOpenReader(ctx, filepath.Join(path, "brightness"))
		maxFile := dwmbar.NewFileOpenReader(ctx, filepath.Join(path, "max_brightness"))
		return func() (fmt.Stringer, error) {
			valueState, _ := valueFile.Read() // parseBrightness reports empty states
			maxState, _ := maxFile.Read()
			return parseBrightness(valueState, maxState)
		}
	}
	return func() (fmt.Stringer, error) {
		path := dwmbar.FindFirstMatch(args.Path)
		if path == "" {
			return getterNoPath()
		}
		return parseBrightness(
			dwmbar.ReadFile(filepath.Join(path, "brightness")),
			dwmbar.ReadFile(filepath.Join(path, "max_brightness")),
		)
	}
}

func getterNoPath() (fmt.Stringer, error) {
	return brightness{}, errors.New("empty brightness path")
}

func parseBrightness(valueState, maxState string) (brightness, error) {
	if valueState == "" {
		return brightness{}, fmt.Errorf("valueState is empty")
	}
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

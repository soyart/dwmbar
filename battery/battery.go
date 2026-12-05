package battery

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"dwmbar"
	v2 "dwmbar/v2"
)

type battery struct {
	percentage uint
	status     string
}

type Args struct {
	Cache bool `json:"cache"`
}

func (b battery) String() string {
	if b.status == "" {
		return fmt.Sprintf("battery(unknown): %d%%", b.percentage)
	}
	return fmt.Sprintf("battery(%s): %d%%", b.status, b.percentage)
}

func New(interval time.Duration, args Args) v2.Provider {
	return v2.Poll(interval, NewGetter(args))
}

func NewGetter(args Args) dwmbar.Getter {
	const pattern = "/sys/class/power_supply/BAT*"
	if args.Cache {
		cachedPath := dwmbar.FindFirstMatch(pattern)
		return func() (fmt.Stringer, error) {
			return getBattery(cachedPath)
		}
	}
	return func() (fmt.Stringer, error) {
		path := dwmbar.FindFirstMatch(pattern)
		return getBattery(path)
	}
}

func getBattery(path string) (battery, error) {
	if path == "" {
		return battery{}, errors.New("empty battery path")
	}
	capacityState := dwmbar.ReadFile(filepath.Join(path, "capacity"))
	percent, err := strconv.ParseInt(capacityState, 10, 32)
	if err != nil {
		return battery{}, err
	}
	statusState := dwmbar.ReadFile(filepath.Join(path, "status"))
	return battery{
		percentage: uint(percent),
		status:     strings.ToLower(statusState),
	}, nil
}

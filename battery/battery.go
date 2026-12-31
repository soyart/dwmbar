package battery

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"dwmbar"
)

const DefaultPath = "/sys/class/power_supply/BAT*"

type battery struct {
	percentage uint
	status     string
}

type Args struct {
	Cache bool   `json:"cache"`
	Path  string `json:"path,omitempty"`
}

func (b battery) String() string {
	if b.status == "" {
		return fmt.Sprintf("battery(unknown): %d%%", b.percentage)
	}
	return fmt.Sprintf("battery(%s): %d%%", b.status, b.percentage)
}

// NewGetter returns a getter for the first battery.
func NewGetter(ctx context.Context, args Args) dwmbar.Getter {
	if len(args.Path) == 0 {
		args.Path = DefaultPath
	}
	if args.Cache {
		path := dwmbar.FindFirstMatch(args.Path)
		if path == "" {
			return getterNoPath
		}
		capacityFile := dwmbar.NewFileOpenReader(ctx, filepath.Join(path, "capacity"))
		statusFile := dwmbar.NewFileOpenReader(ctx, filepath.Join(path, "status"))
		return func() (fmt.Stringer, error) {
			capacityState, _ := capacityFile.Read() // parseBattery reports empty capacity
			statusState, _ := statusFile.Read()     // Empty status is shown as unknown
			return parseBattery(capacityState, statusState)
		}
	}
	return func() (fmt.Stringer, error) {
		path := dwmbar.FindFirstMatch(args.Path)
		if path == "" {
			return getterNoPath()
		}
		return parseBattery(
			dwmbar.ReadFile(filepath.Join(path, "capacity")),
			dwmbar.ReadFile(filepath.Join(path, "status")),
		)
	}
}

func getterNoPath() (fmt.Stringer, error) {
	return battery{}, errors.New("empty battery path")
}

func parseBattery(capacityState, statusState string) (battery, error) {
	percent, err := strconv.ParseInt(capacityState, 10, 32)
	if err != nil {
		return battery{}, err
	}
	return battery{
		percentage: uint(percent),
		status:     strings.ToLower(statusState),
	}, nil
}

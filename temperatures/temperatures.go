package temperatures

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"

	"dwmbar"
)

const (
	PatternAMD   = "/sys/bus/pci/drivers/k10temp/*/hwmon/hwmon*/temp*_input"
	PatternIntel = "/sys/bus/platform/drivers/coretemp/*/hwmon/hwmon*/temp*_input"
	PatternNVMe  = "/sys/class/nvme/nvme*/hwmon*/temp*_input"
	PatternAll   = "/sys/class/hwmon/hwmon*/temp*_input" // Every sensor, including the ones above
)

type temperature struct {
	cpus  []int
	merge bool
}

type Args struct {
	Cache    bool     `json:"cache"`
	Merge    bool     `json:"merge"`              // Merge multiple temps into an average
	Patterns []string `json:"patterns,omitempty"` // Globs of temp*_input files to read, empty means [PatternsCPU]
}

func PatternsCPU() []string {
	return []string{
		PatternAMD,
		PatternIntel,
	}
}

// NewGetter returns a getter for args.Patterns.
// If args.Cache is true, it keeps the sensor files open until ctx is done.
func NewGetter(ctx context.Context, args Args) dwmbar.Getter {
	if len(args.Patterns) == 0 {
		args.Patterns = PatternsCPU()
	}
	if args.Cache {
		paths := findPaths(args.Patterns)
		files := make([]*dwmbar.FileOpenReader, len(paths))
		for i := range paths {
			files[i] = dwmbar.NewFileOpenReader(ctx, paths[i])
		}
		return func() (fmt.Stringer, error) {
			states := make([]string, len(files))
			for i := range files {
				states[i], _ = files[i].Read() // Unreadable sensors are skipped
			}
			return parseTemperatures(states, args.Merge)
		}
	}

	return func() (fmt.Stringer, error) {
		paths := findPaths(args.Patterns)
		states := make([]string, len(paths))
		for i := range paths {
			states[i] = dwmbar.ReadFile(paths[i])
		}
		return parseTemperatures(states, args.Merge)
	}
}

func (f temperature) String() string {
	if len(f.cpus) == 0 {
		panic("unexpected empty cpu temperature paths")
	}
	if f.merge {
		avg := float64(0)
		for i := range f.cpus {
			avg += float64(f.cpus[i])
		}
		avg /= float64(len(f.cpus))
		return fmt.Sprintf("temps(avg): %.1f°C", avg)
	}

	s := new(bytes.Buffer)
	s.WriteString("temps:")
	// Try to make it compact for multi-core machines
	for i, temp := range f.cpus {
		fmt.Fprintf(s, " cpus[%d]:%d", i, temp)
	}
	return s.String()
}

func findPaths(patterns []string) []string {
	var paths []string
	for _, pattern := range patterns {
		paths = append(paths, dwmbar.FindAllMatches(pattern)...)
	}
	return paths
}

// parseTemperatures parses what was read from each sensor, skipping empty ones
func parseTemperatures(states []string, merge bool) (temperature, error) {
	temps := make([]int, 0, len(states))
	for _, state := range states {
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
	// No sensors, or none is readable, e.g. when their device is off
	if len(temps) == 0 {
		return temperature{}, errors.New("null")
	}
	return temperature{cpus: temps, merge: merge}, nil
}

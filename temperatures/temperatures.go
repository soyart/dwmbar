package temperatures

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"

	"dwmbar"
)

type temperature struct {
	cpus  []int
	merge bool
}

type Args struct {
	Cache    bool     `json:"cache"`
	Merge    bool     `json:"merge"`    // Merge multiple temps into an average
	Patterns []string `json:"patterns"` // Globs of temp*_input files to read, empty means [PatternsCPU]
}

// PatternsCPU returns globs that only match CPU sensors, on AMD and Intel.
//
// They go through the driver's directory because hwmon numbers may change between boots,
// and /sys/class/hwmon also lists other devices, e.g. disks, wifi and GPUs,
// some of which are slow to read.
func PatternsCPU() []string {
	return []string{
		"/sys/bus/pci/drivers/k10temp/*/hwmon/hwmon*/temp*_input",
		"/sys/bus/platform/drivers/coretemp/*/hwmon/hwmon*/temp*_input",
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

func NewGetter(args Args) dwmbar.Getter {
	patterns := args.Patterns
	if len(patterns) == 0 {
		patterns = PatternsCPU()
	}
	if args.Cache {
		paths := findPaths(patterns)
		return func() (fmt.Stringer, error) {
			return getTemperatures(paths, args.Merge)
		}
	}
	return func() (fmt.Stringer, error) {
		return getTemperatures(findPaths(patterns), args.Merge)
	}
}

func findPaths(patterns []string) []string {
	var paths []string
	for _, pattern := range patterns {
		paths = append(paths, dwmbar.FindAllMatches(pattern)...)
	}
	return paths
}

func getTemperatures(paths []string, merge bool) (temperature, error) {
	if len(paths) == 0 {
		return temperature{}, errors.New("null")
	}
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
	// Sensors can exist but be unreadable, e.g. when their device is off
	if len(temps) == 0 {
		return temperature{}, errors.New("null")
	}
	return temperature{cpus: temps, merge: merge}, nil
}

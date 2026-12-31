package fans

import (
	"bytes"
	"context"
	"fmt"
	"strconv"

	"dwmbar"
)

const DefaultPath = "/sys/class/hwmon/hwmon*/fan*_input"

type fans struct {
	rpms  []uint32 // rpms stores RPMs of <limit> fans
	limit uint16   // limit defines max number of fans to show on the status bar
}

type Args struct {
	Cache bool   `json:"cache"`
	Limit uint16 `json:"limit"`
	Path  string `json:"path,omitempty"`
}

func (f fans) String() string {
	if len(f.rpms) == 0 {
		return "rpm: no data"
	}
	result := bytes.NewBufferString("rpm:")
	for _, r := range f.rpms {
		fmt.Fprintf(result, " %d", r)
	}
	return result.String()
}

// NewGetter returns a getter for the first args.Limit fans, or all if it's 0.
func NewGetter(ctx context.Context, args Args) dwmbar.Getter {
	if len(args.Path) == 0 {
		args.Path = DefaultPath
	}
	if args.Cache {
		paths := findPaths(args.Path, args.Limit)
		files := make([]*dwmbar.FileOpenReader, len(paths))
		for i := range paths {
			files[i] = dwmbar.NewFileOpenReader(ctx, paths[i])
		}
		return func() (fmt.Stringer, error) {
			states := make([]string, len(files))
			for i := range files {
				states[i], _ = files[i].Read() // Unreadable fans are shown as 0
			}
			return parseFans(states, args.Limit)
		}
	}
	return func() (fmt.Stringer, error) {
		paths := findPaths(args.Path, args.Limit)
		states := make([]string, len(paths))
		for i := range paths {
			states[i] = dwmbar.ReadFile(paths[i])
		}
		return parseFans(states, args.Limit)
	}
}

func findPaths(pattern string, limit uint16) []string {
	paths := dwmbar.FindAllMatches(pattern)
	if limit > 0 && len(paths) > int(limit) {
		return paths[:limit]
	}
	return paths
}

// parseFans parses what was read from each fan. There must be at most limit states, if it's not 0
func parseFans(states []string, limit uint16) (fans, error) {
	rpms := make([]uint32, max(len(states), int(limit)))
	for i, state := range states {
		if state == "" {
			continue
		}
		rpm, err := strconv.ParseUint(state, 10, 32)
		if err != nil {
			return fans{}, fmt.Errorf("failed to parse rpm '%s': %w", state, err)
		}
		rpms[i] = uint32(rpm)
	}
	return fans{rpms: rpms}, nil
}

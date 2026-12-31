package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"dwmbar"
	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/engine/v2"
	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/thermals"
	"dwmbar/volume"
	"dwmbar/wifi"
)

const (
	ConfigLocationEnv     = "DWMBAR_CONFIG"
	ConfigLocationDefault = ".config/dwmbar/config.json"
)

type Config struct {
	Title        string                          `json:"title"`
	AutoReload   duration                        `json:"auto_reload"`
	Fields       []string                        `json:"fields"`
	Clock        WithInterval[clock.Args]        `json:"clock"`
	Volume       WithInterval[volume.Args]       `json:"volume"`
	Fans         WithInterval[fans.Args]         `json:"fans"`
	Temperatures WithInterval[temperatures.Args] `json:"temperatures"`
	Battery      WithInterval[battery.Args]      `json:"battery"`
	Brightness   WithInterval[brightness.Args]   `json:"brightness"`
	Wifi         WithInterval[wifi.Args]         `json:"wifi"`

	Thermals *WithInterval[thermals.Args] `json:"thermals,omitempty"`
}

func (c Config) DisplayOrder() []dwmbar.Kind {
	return dwmbar.KindsFromStrings(c.Fields)
}

func New() (Config, error) {
	configPath, err := Path()
	if err != nil {
		return Config{}, err
	}
	j, err := os.ReadFile(configPath)
	if err != nil {
		// Use default if no config is found
		if errors.Is(err, os.ErrNotExist) {
			return Default(), nil
		}
		// Other read errors are not tolerated
		fmt.Fprintf(os.Stderr, "reading config file '%s': %s\n", configPath, err.Error())
		return Config{}, err
	}
	return NewFromJSON(j), nil
}

func NewFromJSON(j []byte) Config {
	var conf Config
	err := json.Unmarshal(j, &conf)
	if err != nil {
		return Default()
	}
	return overrideEmpty(conf)
}

func Default() Config {
	return Config{
		Title:      usernameAtHost(),
		AutoReload: duration(time.Second * 15),
		Fields: func() []string {
			all := dwmbar.KindsDefault()
			return dwmbar.KindStrings(all[:])
		}(),
		Clock: WithInterval[clock.Args]{
			Interval: duration(time.Millisecond * 400),
			Settings: clock.Args{
				// https://go.dev/src/time/format.go
				Layout: clock.LayoutDefault,
			},
		},
		Volume: WithInterval[volume.Args]{
			Interval: duration(time.Second),
			Settings: volume.Args{
				Backend: volume.BackendPipewireSocket,
			},
		},
		Fans: WithInterval[fans.Args]{
			Interval: duration(time.Second),
			Settings: fans.Args{
				Cache: true,
				Limit: 2,
			},
		},
		Temperatures: WithInterval[temperatures.Args]{
			Interval: duration(time.Second * 5),
			Settings: temperatures.Args{
				Cache:    true,
				Merge:    true,
				Patterns: temperatures.PatternsCPU(),
			},
		},
		Battery: WithInterval[battery.Args]{
			Interval: duration(time.Second * 5),
			Settings: battery.Args{
				Cache: true,
			},
		},
		Brightness: WithInterval[brightness.Args]{
			Interval: duration(time.Millisecond * 500),
			Settings: brightness.Args{
				Cache: true,
			},
		},
		Wifi: WithInterval[wifi.Args]{
			Interval: duration(time.Second * 10), // Heartbeat interval for signal fallback
			Settings: wifi.Args{
				Backend: wifi.BackendAuto,
			},
		},
		Thermals: &WithInterval[thermals.Args]{
			Interval: duration(time.Second * 3),
			Settings: thermals.Args{
				Ordering: thermals.OrderingTempsFirst,
			},
		},
	}
}

func (c Config) Layout() engine.Layout {
	return engine.Layout{
		Title: c.Title,
		Slots: c.Slots(),
	}
}

func (c Config) Slots() []engine.Slot {
	kinds := dwmbar.KindsFromStrings(c.Fields)
	slots := make([]engine.Slot, len(c.Fields))
	for i, cf := range c.Fields {
		kind := kinds[i]
		if kind.String() != cf {
			panic("unexpected value " + cf)
		}
		slots[i] = engine.Slot{
			Kind:     kind,
			Provider: c.provider(kind),
		}
	}
	return slots
}

func (c Config) provider(k dwmbar.Kind) engine.Provider {
	switch k {
	case dwmbar.KindVolume:
		return volume.New(
			c.Volume.IntervalDuration(),
			c.Volume.Settings,
		)
	case dwmbar.KindWifi:
		return wifi.New(
			c.Wifi.IntervalDuration(),
			c.Wifi.Settings,
		)
	case dwmbar.KindClock:
		return clock.New(
			c.Clock.IntervalDuration(),
			c.Clock.Settings,
		)
	case dwmbar.KindBattery:
		return battery.New(
			c.Battery.IntervalDuration(),
			c.Battery.Settings,
		)
	case dwmbar.KindBrightness:
		return brightness.New(
			c.Brightness.IntervalDuration(),
			c.Brightness.Settings,
		)
	case dwmbar.KindTemperatures:
		return temperatures.New(
			c.Temperatures.IntervalDuration(),
			c.Temperatures.Settings,
		)
	case dwmbar.KindFans:
		return fans.New(
			c.Fans.IntervalDuration(),
			c.Fans.Settings,
		)
	case dwmbar.KindThermals:
		if c.Thermals == nil {
			return engine.ProviderError(errors.New("missing config"))
		}
		// Special config: thermals borrows others' config values
		cfg := *c.Thermals
		return thermals.New(
			cfg.IntervalDuration(),
			cfg.Settings,
			c.Temperatures.Settings,
			c.Fans.Settings,
		)
	}
	return engine.ProviderError(fmt.Errorf("unexpected field name '%s'", k))
}

type WithInterval[T any] struct {
	Interval duration `json:"interval"`
	Settings T        `json:"settings"`
}

func (w WithInterval[T]) IntervalDuration() time.Duration {
	return w.Interval.Duration()
}

// duration wraps time.duration with flexible JSON unmarshaling.
// Accepts: "1s", "500ms", "5m" (Go duration strings) or numbers (seconds).
type duration time.Duration

func (d duration) Duration() time.Duration {
	return time.Duration(d)
}

// Marshal into strings like "1s", "1d"
func (d duration) MarshalJSON() ([]byte, error) {
	if d < 0 {
		return nil, fmt.Errorf("negative duration %v", d.Duration())
	}
	return fmt.Appendf(nil, "\"%s\"", d.Duration().String()), nil
}

// Parse
func (d *duration) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch value := v.(type) {
	case string:
		dur, err := time.ParseDuration(value)
		if err != nil {
			return err
		}
		*d = duration(dur)
	case float64:
		// Interpret as seconds
		*d = duration(time.Duration(value * float64(time.Second)))
	default:
		return fmt.Errorf("invalid duration type: %T", v)
	}
	return nil
}

func Path() (string, error) {
	env, ok := os.LookupEnv(ConfigLocationEnv)
	if ok && env != "" {
		return env, nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ConfigLocationDefault), nil
}

func overrideEmpty(conf Config) Config {
	if conf.Title == "" {
		conf.Title = usernameAtHost()
	}
	if len(conf.Fields) == 0 {
		all := dwmbar.KindsDefault()
		conf.Fields = make([]string, len(all))
		for i := range all {
			conf.Fields[i] = all[i].String()
		}
	}
	return conf
}

func usernameAtHost() string {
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

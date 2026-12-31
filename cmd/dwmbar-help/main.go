package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"dwmbar"
	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/thermals"
	"dwmbar/volume"
	"dwmbar/wifi"
)

func main() {
	args := os.Args
	arg := ""
	if len(args) > 1 {
		arg = args[1]
	}
	switch arg {
	case "--list-fields", "--list":
		b := new(bytes.Buffer)
		for _, s := range dwmbar.KindStrings(dwmbar.Kinds()) {
			fmt.Fprintln(b, s)
		}
		os.Stdout.Write(b.Bytes())
		os.Exit(0)

	case "--example", "-e", "-o", "-p": // Print example JSON config
		j, err := json.MarshalIndent(config.Default(), "", "\t")
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(os.Stdout, "%s\n", j)
		os.Exit(0)

	case "--help", "-h":
		os.Stdout.WriteString(`dwmbar-help synopsis
--list    [-l]        List all known fields
--example [-e,-o,-p]  Print example JSON config
--help    [-h]        Show help for dwmbar-help (this message)

If no flags are given, dwmbar-help prints the long help message
`)
		os.Exit(0)
	}

	// Default mode is print long help message
	os.Stdout.WriteString(`dwmbar

The dwmbar project provides implementations of configurable text-based status bar with many fields and options.
The status bar is just a string, repeatedly updated with values from each field's "provider".

The dwmbar project provides 3 executables:
- dwmbar       The original Go dwmbar
- dwmbar2      Improved version of dwmbar, with live reload and enhanced "watcher" pattern support
- dwmbar-help  Standalone help program that can also print default config with --example or -e flag

Both dwmbar and dwmbar2 use the same JSON configuration, but behavior might be different.

The ordering of fields is configured with 'fields' key. If left empty, default layout is used.
Each field can also be configured with its own configuration, under its respective top-level config field.
For example, the 'clock' field can be configured with JSON key 'clock'.

Run 'dwmbar-help -e' for default JSON config.

Default configuration is ~/.config/dwmbar/config.json, but it can be overridden with env DWMBAR_CONFIG.
Below are some of the help info for each field.

`)
	printLongHelp(os.Stdout)
}

type fieldHelp struct {
	kind        string
	fieldType   fieldType
	provider    providerType
	info        any
	backends    any
	exampleConf any
}

type fieldType int

type providerType int

const (
	fieldNormal fieldType = iota
	fieldMerged
)

const (
	providerPoller providerType = iota
	providerWatcher
	providerBoth
)

func (f fieldType) String() string {
	switch f {
	case fieldNormal:
		return "NORMAL: standalone field"
	case fieldMerged:
		return "MERGED: aggregates/merges other fields"
	}
	panic("unexpected flag")
}

func (f providerType) String() string {
	switch f {
	case providerPoller:
		return "POLLER: polls at every interval"
	case providerWatcher:
		return "WATCHER: watches live updates"
	case providerBoth:
		return "POLLER+WATCHER: configurable, depending on backend and implementations"
	}
	panic("unexpected flag")
}

func (k fieldHelp) String() string {
	if k.exampleConf != nil {
		j, _ := json.MarshalIndent(k.exampleConf, "\t", "  ")
		return fmt.Sprintf("%s\n\n\tInfo:%s\n\n\tType:%s\n\n\tProvider:%s\n\n\tBackends:%s\n\n\tJSON example:\n\n\t%s", k.kind, printAny(k.info), printAny(k.fieldType), printAny(k.provider), printAny(k.backends), j)
	}
	return fmt.Sprintf("%s\n\n\tInfo:%s\n\n\tType:%s\n\n\tProvider:%s\n\n\tBackends:%s", k.kind, printAny(k.info), printAny(k.fieldType), printAny(k.provider), printAny(k.backends))
}

func printAny(s any) string {
	switch b := s.(type) {
	case fmt.Stringer:
		return fmt.Sprintf("\n\t\t%s", b.String())

	case string:
		return fmt.Sprintf("\n\t\t%s", b)

	case []string:
		return fmt.Sprintf("\n\t\t%s", strings.Join(b, "\n\t\t"))

	case map[string]string:
		buf := bytes.NewBufferString("\n")
		c := 0
		for k, v := range b {
			c++
			fmt.Fprintf(buf, "\t\t%s: %v\n", k, v)
		}
		return buf.String()
	}

	panic("unexpected backend format")
}

func printLongHelp(w io.Writer) {
	for _, kh := range []fieldHelp{
		{
			kind:     dwmbar.KindClock.String(),
			provider: providerPoller,
			info:     "Go wall clock, supporting Go \"time\" package formatting",
			backends: "Go `time.Now().Format(config.Layout)`",
			exampleConf: config.WithInterval[clock.Args]{
				Interval: config.Duration(time.Millisecond * 250),
				Settings: clock.Args{
					Layout: time.DateTime,
				},
			},
		},
		{
			kind:     dwmbar.KindBattery.String(),
			provider: providerPoller,
			info: []string{
				"Battery percentage",
				"If cache is true, sysfs files are found on startup and kept open until the end of lifecycle",
			},
			backends: "[poll] sysfs",
			exampleConf: config.WithInterval[battery.Args]{
				Interval: config.Duration(time.Second * 10),
				Settings: battery.Args{
					Cache: true,
					Path:  battery.DefaultPath,
				},
			},
		},
		{
			kind:     dwmbar.KindBrightness.String(),
			provider: providerPoller,
			info: []string{
				"Screen brightness percentage",
				"If cache is true, sysfs files are found on startup and kept open until the end of lifecycle",
			},
			backends: "[poll] sysfs",
			exampleConf: config.WithInterval[brightness.Args]{
				Interval: config.Duration(time.Millisecond * 500),
				Settings: brightness.Args{
					Cache: true,
					Path:  brightness.DefaultPath,
				},
			},
		},
		{
			kind:     dwmbar.KindTemperatures.String(),
			provider: providerPoller,
			info: []string{
				"Temperature(s) in degree celsius, CPU only by default",
				"If cache is true, sysfs files are found on startup and kept open until the end of lifecycle",
				"Supports merging (averaging) values from multiple sensors",
				"Config `patterns` is a list of globs of sensor files to read. If empty, only CPU sensors are read",
				"AMD CPU: " + temperatures.PatternAMD,
				"Intel CPU: " + temperatures.PatternIntel,
				"NVMe disks: " + temperatures.PatternNVMe,
				"All sensors, some of which are slow to read: " + temperatures.PatternAll,
				"Temperatures can also be shown in `thermals`",
			},
			backends: "[poll] sysfs",
			exampleConf: config.WithInterval[temperatures.Args]{
				Interval: config.Duration(time.Second * 5),
				Settings: temperatures.Args{
					Cache:    true,
					Merge:    false,
					Patterns: append(temperatures.PatternsCPU(), temperatures.PatternNVMe),
				},
			},
		},
		{
			kind:     dwmbar.KindFans.String(),
			provider: providerPoller,
			info: []string{
				"Fans RPM",
				"If cache is true, sysfs files are found on startup and kept open until the end of lifecycle",
				"Supports limiting fan RPMs shown, just in case the machine has too many fans to fit the bar",
				"Fans can also be shown in `thermals`",
			},
			backends: "[poll] sysfs",
			exampleConf: config.WithInterval[fans.Args]{
				Interval: config.Duration(time.Millisecond * 500),
				Settings: fans.Args{
					Cache: true,
					Path:  fans.DefaultPath,
				},
			},
		},
		{
			kind:     dwmbar.KindVolume.String(),
			provider: providerBoth,
			info: []string{
				"Audio sink volume",
				"Supports multiple Linux audio backends",
				"Config `interval` is used to ensure liveness of data",
				"Some implementations use DBus signal watchers, some executes commands",
			},
			backends: map[string]string{
				volume.BackendPulseAudio:       "[poll] dbus poll (no long running dbus conn)",
				volume.BackendPipewire:         "[poll] cmd=wpctl",
				volume.BackendPulseAudioDBus:   "[watch] dbus watcher [dwmbar2 only]",
				volume.BackendPulseAudioSocket: "[watch] unix socket [dwmbar2 only]",
				volume.BackendPipewireSocket:   "[watch] unix socket [dwmbar2 only]",
			},
			exampleConf: config.WithInterval[volume.Args]{
				Interval: config.Duration(time.Millisecond * 500),
				Settings: volume.Args{
					Backend: volume.BackendPulseAudioSocket,
				},
			},
		},
		{
			kind:     dwmbar.KindWifi.String(),
			provider: providerBoth,
			info: []string{
				"WiFi connection (bool)",
				"Supports 2 different backends: IWD and NetworkManager",
				"Config `interval` is used to ensure liveness of data",
				"In dwmbar2, all backends are DBus watchers",
			},
			backends: map[string]string{
				wifi.BackendIwd:            "[poll+watch] dbus",
				wifi.BackendNetworkManager: "[poll+watch] dbus",
				wifi.BackendAuto:           "[poll+watch] dbus (depends on which implementation is selected)",
			},
			exampleConf: config.WithInterval[wifi.Args]{
				Interval: config.Duration(time.Second * 10),
				Settings: wifi.Args{
					Backend: wifi.BackendNetworkManager,
				},
			},
		},
		{
			kind:      dwmbar.KindThermals.String(),
			fieldType: fieldMerged,
			provider:  providerPoller,
			info: []string{
				fmt.Sprintf("Merged %s and %s providers into 1 shared slot with the same timing from config.thermals.interval", dwmbar.KindTemperatures, dwmbar.KindFans),
				"The 2 wrapped providers are constructed from their original config fields (e.g. fans.settings.cache, not under thermals)",
				fmt.Sprintf("The default ordering is %s first, with `ordering`=1 being %s first", dwmbar.KindTemperatures, dwmbar.KindFans),
				fmt.Sprintf("Config `interval` is used to ensure liveness of data from both %s and %s", dwmbar.KindTemperatures, dwmbar.KindFans),
			},
			backends: map[string]string{
				dwmbar.KindTemperatures.String(): "[poll] sysfs",
				dwmbar.KindFans.String():         "[poll] sysfs",
			},
			exampleConf: config.WithInterval[thermals.Args]{
				Interval: config.Duration(time.Second * 10),
				Settings: thermals.Args{
					Ordering: 1,
				},
			},
		},
	} {
		fmt.Fprintln(w, kh)
		io.WriteString(w, "\n")
	}
}

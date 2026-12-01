package main

import (
	"os"

	"dwmbar"

	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/volume"
	"dwmbar/wifi"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err.Error())
	}
	conf, err := config.NewDefaultConfig(home)
	if err != nil {
		panic(err.Error())
	}
	run(conf)
}

func run(c config.Config) {
	display := c.DisplayOrder()
	updates := make(chan dwmbar.Field, len(display)+1)
	for _, k := range display {
		switch k {
		case dwmbar.KindClock:
			go dwmbar.Poll(
				k,
				updates,
				clock.NewGetter(c.Clock.Settings),
				c.Clock.Interval.Duration(),
			)

		case dwmbar.KindVolume:
			go dwmbar.Poll(
				k,
				updates,
				volume.NewGetter(c.Volume.Settings),
				c.Volume.Interval.Duration(),
			)

		case dwmbar.KindFans:
			go dwmbar.Poll(
				k,
				updates,
				fans.NewGetter(c.Fans.Settings),
				c.Fans.Interval.Duration(),
			)

		case dwmbar.KindBattery:
			go dwmbar.Poll(
				k,
				updates,
				battery.NewGetter(c.Battery.Settings),
				c.Battery.Interval.Duration(),
			)

		case dwmbar.KindBrightness:
			go dwmbar.Poll(
				k,
				updates,
				brightness.NewGetter(c.Brightness.Settings),
				c.Brightness.Interval.Duration(),
			)

		case dwmbar.KindTemperatures:
			go dwmbar.Poll(
				k,
				updates,
				temperatures.NewGetter(c.Temperatures.Settings),
				c.Temperatures.Interval.Duration(),
			)

		case dwmbar.KindWifi:
			// Real-time wifi status
			go dwmbar.Live(
				k,
				updates,
				wifi.NewWatcher(c.Wifi.Settings),
			)
			// Backup interval poller to fallback to
			go dwmbar.Poll(
				k,
				updates,
				wifi.NewGetter(c.Wifi.Settings),
				c.Wifi.Interval.Duration(),
			)
		}
	}

	// Only print when new change arrives
	// We test string for equality
	b := dwmbar.Bar{
		Title:  c.Title,
		Values: dwmbar.NewStates(display),
	}
	lastOutput := ""
	for update := range updates {
		b.Values.Set(update)
		output := b.String()
		if output == lastOutput {
			continue
		}
		os.Stdout.Write([]byte(output))
		lastOutput = output
	}
}

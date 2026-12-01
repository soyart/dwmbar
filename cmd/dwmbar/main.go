package main

import (
	"os"

	"dwmbar/bar"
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
	updates := make(chan bar.Field, len(display)+1)
	for _, k := range display {
		switch k {
		case bar.KindClock:
			go bar.Poll(
				k,
				updates,
				clock.NewPoller(c.Clock.Settings),
				c.Clock.Interval.Duration(),
			)

		case bar.KindVolume:
			go bar.Poll(
				k,
				updates,
				volume.NewPoller(c.Volume.Settings),
				c.Volume.Interval.Duration(),
			)

		case bar.KindFans:
			go bar.Poll(
				k,
				updates,
				fans.NewPoller(c.Fans.Settings),
				c.Fans.Interval.Duration(),
			)

		case bar.KindBattery:
			go bar.Poll(
				k,
				updates,
				battery.NewPoller(c.Battery.Settings),
				c.Battery.Interval.Duration(),
			)

		case bar.KindBrightness:
			go bar.Poll(
				k,
				updates,
				brightness.NewPoller(c.Brightness.Settings),
				c.Brightness.Interval.Duration(),
			)

		case bar.KindTemperatures:
			go bar.Poll(
				k,
				updates,
				temperatures.NewPoller(c.Temperatures.Settings),
				c.Temperatures.Interval.Duration(),
			)

		case bar.KindWifi:
			// Real-time wifi status
			go bar.Live(
				k,
				updates,
				wifi.NewWatcher(c.Wifi.Settings),
			)
			// Backup interval poller to fallback to
			go bar.Poll(
				k,
				updates,
				wifi.NewPoller(c.Wifi.Settings),
				c.Wifi.Interval.Duration(),
			)
		}
	}

	// Only print when new change arrives
	// We test string for equality
	b := bar.Bar{
		Title:  c.Title,
		Values: bar.NewStates(display),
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

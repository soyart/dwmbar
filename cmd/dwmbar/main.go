package main

import (
	"os"

	"dwmbar"
	v1 "dwmbar/v1"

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
	conf, err := config.New()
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
			go v1.Poll(
				k,
				updates,
				clock.NewGetter(c.Clock.Settings),
				c.Clock.Interval.Duration(),
			)

		case dwmbar.KindVolume:
			go v1.Poll(
				k,
				updates,
				volume.NewGetter(c.Volume.Settings),
				c.Volume.Interval.Duration(),
			)

		case dwmbar.KindFans:
			go v1.Poll(
				k,
				updates,
				fans.NewGetter(c.Fans.Settings),
				c.Fans.Interval.Duration(),
			)

		case dwmbar.KindBattery:
			go v1.Poll(
				k,
				updates,
				battery.NewGetter(c.Battery.Settings),
				c.Battery.Interval.Duration(),
			)

		case dwmbar.KindBrightness:
			go v1.Poll(
				k,
				updates,
				brightness.NewGetter(c.Brightness.Settings),
				c.Brightness.Interval.Duration(),
			)

		case dwmbar.KindTemperatures:
			go v1.Poll(
				k,
				updates,
				temperatures.NewGetter(c.Temperatures.Settings),
				c.Temperatures.Interval.Duration(),
			)

		case dwmbar.KindWifi:
			// Real-time wifi status
			go v1.Live(
				k,
				updates,
				wifi.NewWatcher(c.Wifi.Settings),
			)
			// Backup interval poller to fallback to
			go v1.Poll(
				k,
				updates,
				wifi.NewGetter(c.Wifi.Settings),
				c.Wifi.Interval.Duration(),
			)
		}
	}

	// Only print when new change arrives
	// We test string for equality
	b := v1.Bar{
		Title:  c.Title,
		Values: v1.Init(display),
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

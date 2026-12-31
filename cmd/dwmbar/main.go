package main

import (
	"context"
	"os"

	"dwmbar"
	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	"dwmbar/engine/v1"
	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/thermals"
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
			go engine.Poll(
				k,
				updates,
				clock.NewGetter(c.Clock.Settings),
				c.Clock.IntervalDuration(),
			)

		case dwmbar.KindVolume:
			go engine.Poll(
				k,
				updates,
				volume.NewGetter(c.Volume.Settings),
				c.Volume.IntervalDuration(),
			)

		case dwmbar.KindFans:
			go engine.Poll(
				k,
				updates,
				fans.NewGetter(context.Background(), c.Fans.Settings),
				c.Fans.IntervalDuration(),
			)

		case dwmbar.KindBattery:
			go engine.Poll(
				k,
				updates,
				battery.NewGetter(context.Background(), c.Battery.Settings),
				c.Battery.IntervalDuration(),
			)

		case dwmbar.KindBrightness:
			go engine.Poll(
				k,
				updates,
				brightness.NewGetter(context.Background(), c.Brightness.Settings),
				c.Brightness.IntervalDuration(),
			)

		case dwmbar.KindTemperatures:
			go engine.Poll(
				k,
				updates,
				temperatures.NewGetter(context.Background(), c.Temperatures.Settings),
				c.Temperatures.IntervalDuration(),
			)

		case dwmbar.KindThermals:
			go engine.Poll(
				k,
				updates,
				thermals.NewGetter(context.Background(), c.Thermals.Settings, c.Temperatures.Settings, c.Fans.Settings),
				c.Thermals.IntervalDuration(),
			)

		case dwmbar.KindWifi:
			// Real-time wifi status
			go engine.Live(
				k,
				updates,
				wifi.NewWatcher(c.Wifi.Settings),
			)
			// Backup interval poller to fallback to
			go engine.Poll(
				k,
				updates,
				wifi.NewGetter(c.Wifi.Settings),
				c.Wifi.IntervalDuration(),
			)
		}
	}

	// Only print when new change arrives
	// We test string for equality
	b := engine.Bar{
		Title:  c.Title,
		Values: engine.Init(display),
	}
	lastOutput := ""
	for update := range updates {
		b.Values.Update(update)
		output := b.String()
		if output == lastOutput {
			continue
		}
		os.Stdout.Write([]byte(output))
		lastOutput = output
	}
}

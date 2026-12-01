package provider

import (
	"os"
	"time"

	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"

	"dwmbar"
)

type Provider interface {
	Reload(config config.Config)
	Start(k dwmbar.Kind, c chan<- dwmbar.Field)
}

type Engine struct {
	config    config.Config
	bar       dwmbar.Bar
	providers []Provider
}

func Run() error {
	conf, err := config.NewDefaultConfig("~")
	if err != nil {
		return err
	}
	output := make(chan dwmbar.Field)
	display := conf.DisplayOrder()
	providers := make([]Provider, len(display))

	e := Engine{
		config: conf,
		bar: dwmbar.Bar{
			Title:  conf.Title,
			Values: dwmbar.NewStates(display),
		},
	}

	for i, kind := range display {
		switch kind {
		case dwmbar.KindClock:
			providers[i] = NewPollerV2(
				e.config,
				clock.NewGetter,
				func(c config.Config) time.Duration {
					return c.Clock.Interval.Duration()
				},
				func(c config.Config) clock.Args {
					return c.Clock.Settings
				},
			)
		case dwmbar.KindBattery:
			providers[i] = NewPollerV2(
				e.config,
				battery.NewGetter,
				func(c config.Config) time.Duration {
					return c.Battery.Interval.Duration()
				},
				func(c config.Config) battery.Args {
					return c.Battery.Settings
				},
			)

		case dwmbar.KindBrightness:
			providers[i] = NewPollerV2(
				e.config,
				brightness.NewGetter,
				func(c config.Config) time.Duration {
					return c.Brightness.Interval.Duration()
				},
				func(c config.Config) brightness.Args {
					return c.Brightness.Settings
				},
			)
		}
	}

	// Watch config changes
	go func(e *Engine) {
		for {
			time.Sleep(time.Second * 30)
			confNew, err := config.NewDefaultConfig("~")
			if err != nil {
				continue
			}
			if !e.config.ShouldReload(confNew) {
				continue
			}
			e.config = confNew
			for i := range providers {
				e.providers[i].Reload(e.config)
			}
		}
	}(&e)

	// Spawn providers
	go func(e *Engine) {
		for i, kind := range e.config.DisplayOrder() {
			e.providers[i].Start(kind, output)
		}
	}(&e)

	lastOutput := ""
	for update := range output {
		e.bar.Values.Set(update)
		output := e.bar.String()
		if output == lastOutput {
			continue
		}
		os.Stdout.Write([]byte(output))
		lastOutput = output
	}

	// Print to stdout
	return nil
}

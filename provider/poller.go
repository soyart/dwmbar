package provider

import (
	"fmt"
	"sync"
	"time"

	"dwmbar/config"

	"dwmbar"
)

// PollerV2 works like [Poll] but allow live reloading config when running
type PollerV2[C comparable, T fmt.Stringer] struct {
	sync.RWMutex
	getterConfig       C
	getterFactory      FactoryGetter[C, T]
	getterInterval     time.Duration
	reloadInterval     func(config.Config) time.Duration
	reloadGetterConfig func(config.Config) C
}

type FactoryGetter[C comparable, T fmt.Stringer] func(c C) dwmbar.Getter[T]

func NewPollerV2[C comparable, T fmt.Stringer](
	config config.Config,
	factory FactoryGetter[C, T],
	interval func(config.Config) time.Duration,
	reload func(config.Config) C,
) *PollerV2[C, T] {
	return &PollerV2[C, T]{
		RWMutex:            sync.RWMutex{},
		getterConfig:       reload(config),
		getterFactory:      factory,
		getterInterval:     interval(config),
		reloadGetterConfig: reload,
		reloadInterval:     interval,
	}
}

func (p *PollerV2[C, T]) Reload(config config.Config) {
	p.Lock()
	defer p.Unlock()
	p.getterInterval, p.getterConfig = p.reloadInterval(config), p.reloadGetterConfig(config)
}

func (p *PollerV2[C, T]) args() (time.Duration, C) {
	p.RLock()
	defer p.RUnlock()
	return p.getterInterval, p.getterConfig
}

func (p *PollerV2[C, T]) Start(k dwmbar.Kind, c chan<- dwmbar.Field) {
	interval, config := p.args()
	if interval == 0 {
		interval = 1 * time.Second
	}

	lastOutput := ""
	lastConfig := config
	getter := p.getterFactory(config)

	for {
		interval, config := p.args()
		if config != lastConfig {
			lastConfig = p.getterConfig
			getter = p.getterFactory(p.getterConfig)
		}
		result, err := getter()
		if err != nil {
			c <- dwmbar.Field{
				Kind: k,
				Err:  err,
			}
			lastOutput = err.Error()
			time.Sleep(interval)
			continue
		}

		s := result.String()
		if s != lastOutput {
			c <- dwmbar.Field{
				Kind:  k,
				Value: result,
			}
			lastOutput = s
		}
		time.Sleep(interval)
	}
}

package temperatures

import (
	"context"
	"time"

	"dwmbar/engine/v2"
)

func New(interval time.Duration, args Args) engine.Provider {
	return func(ctx context.Context, emit engine.Emit) {
		engine.Poll(interval, NewGetter(ctx, args))(ctx, emit)
	}
}

package thermals_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/thermals"
)

func TestDebugThermals(t *testing.T) {
	if testing.Short() {
		t.Skip("skip")
	}

	t.Run("default ordering=0", func(t *testing.T) {
		testDebugThermals(
			t,
			thermals.Args{},
			temperatures.Args{
				Cache: true,
				Merge: true,
			},
			fans.Args{
				Cache: true,
				Limit: 3,
			},
		)
	})

	t.Run("ordering=1", func(t *testing.T) {
		testDebugThermals(
			t,
			thermals.Args{
				Ordering: thermals.OrderingTempsLast,
			},
			temperatures.Args{
				Cache: true,
				Merge: true,
			},
			fans.Args{
				Cache: true,
				Limit: 3,
			},
		)
	})
}

func testDebugThermals(
	t *testing.T,
	args thermals.Args,
	argsTemps temperatures.Args,
	argsFans fans.Args,
) {
	t.Helper()
	poller := thermals.New(
		time.Second,
		args,
		argsTemps,
		argsFans,
	)
	ctx, cancel := context.WithCancel(t.Context())
	go poller(ctx, func(v fmt.Stringer, err error) {
		if err != nil {
			fmt.Printf("%s\n", err.Error())
			return
		}
		fmt.Printf("%s\n", v.String())
	})
	time.Sleep(time.Second * 3)
	cancel()
}

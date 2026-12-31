package thermals_test

import (
	"fmt"
	"os"
	"syscall"
	"testing"
	"time"

	"dwmbar"
	"dwmbar/config"
	"dwmbar/fans"
	"dwmbar/temperatures"
)

// BenchmarkThermals reads this machine's sensors, using the default config.
//
// read=temps and read=fans are the getters on their own. Compare read=both to them:
// if impl=concurrent takes about as long as the slower getter, the reads overlap.
// If it takes about as long as their sum, something below us (e.g. the driver or
// the embedded controller) serializes them, and the goroutines gain nothing.
func BenchmarkThermals(b *testing.B) {
	requireSensors(b, "/sys/class/hwmon/hwmon*/temp*_input")
	requireSensors(b, "/sys/class/hwmon/hwmon*/fan*_input")

	c := config.Default()
	temps := dwmbar.GetterKind{
		Kind:   dwmbar.KindTemperatures,
		Getter: temperatures.NewGetter(b.Context(), c.Temperatures.Settings),
	}
	rpms := dwmbar.GetterKind{
		Kind:   dwmbar.KindFans,
		Getter: fans.NewGetter(b.Context(), c.Fans.Settings),
	}
	// The merged getters keep errors in their fields, so check for errors here:
	// a getter that fails early would look fast.
	for _, g := range []dwmbar.GetterKind{temps, rpms} {
		if _, err := g.Getter(); err != nil {
			b.Fatalf("%s: %v", g.Kind, err)
		}
	}

	b.Run("read=temps", func(b *testing.B) { benchGetter(b, temps.Getter) })
	b.Run("read=fans", func(b *testing.B) { benchGetter(b, rpms.Getter) })
	b.Run("read=both/impl=sequential", func(b *testing.B) {
		benchGetter(b, dwmbar.MergeGetters(" ", temps, rpms))
	})
	b.Run("read=both/impl=concurrent", func(b *testing.B) {
		benchGetter(b, dwmbar.MergeGettersConcurrent(" ", temps, rpms))
	})
}

// benchGetter reports the CPU time of the process (user+system) next to the
// wall time, as most of a sensor read may be spent waiting.
func benchGetter(b *testing.B, g dwmbar.Getter) {
	b.Helper()
	b.ReportAllocs()
	start := cpuTime(b)
	for b.Loop() {
		if _, err := g(); err != nil {
			b.Fatal(err)
		}
	}
	b.ReportMetric(float64(cpuTime(b)-start)/float64(b.N), "cpu-ns/op")
}

func cpuTime(b *testing.B) time.Duration {
	b.Helper()
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		b.Fatal(err)
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano())
}

// requireSensors skips b if nothing matches pattern, and says why:
// without -v, go test drops the skip's message.
func requireSensors(b *testing.B, pattern string) {
	b.Helper()
	if len(dwmbar.FindAllMatches(pattern)) == 0 {
		fmt.Fprintf(os.Stderr, "skip %s: no sensors at %s\n", b.Name(), pattern)
		b.SkipNow()
	}
}

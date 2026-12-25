//go:build linux

package dwmbar_test

// Benchmarks for comparing dwmbar builds (e.g. Go toolchain upgrades), and the
// two implementations: v1 (cmd/dwmbar) and v2 (cmd/dwmbar2). Benchmarks that
// cover both have an impl=v1|v2 part in their names, for benchstat -col /impl.
//
// Two kinds of benchmarks live here:
//
//   - BenchmarkPoller/*, BenchmarkVolume, BenchmarkWifi, BenchmarkRender,
//     BenchmarkRun: in-process micro benchmarks of the hot paths. Run with -benchmem.
//
//   - BenchmarkProcess: builds the real binaries, runs them with the los config
//     (modules/homev4/sway/dwmbar.nix) for a fixed wall-clock window, and
//     reports steady-state CPU, wakeups, page faults, GC cycles and RSS read
//     from /proc. This is the one that tracks battery impact.
//     Run with -benchtime=1x and -count=N.
//
// See README.md for the comparison recipe.

import (
	"bufio"
	"bytes"
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"dwmbar"
	"dwmbar/battery"
	"dwmbar/brightness"
	"dwmbar/clock"
	"dwmbar/config"
	v1 "dwmbar/engine/v1"
	v2 "dwmbar/engine/v2"
	"dwmbar/fans"
	"dwmbar/temperatures"
	"dwmbar/volume"
	"dwmbar/wifi"
)

// losConfigJSON mirrors dwmbarConfig in los modules/homev4/sway/dwmbar.nix.
const losConfigJSON = `{
  "clock":        {"interval": "1s",    "settings": {"layout": "Monday, Jan 02 > 15:04"}},
  "volume":       {"interval": "200ms", "settings": {"backend": "pipewire"}},
  "fans":         {"interval": "1s",    "settings": {"cache": true, "limit": 2}},
  "temperatures": {"interval": "5s",    "settings": {"cache": true, "merge": true}},
  "battery":      {"interval": "5s",    "settings": {"cache": true}},
  "brightness":   {"interval": "500ms", "settings": {"cache": true}},
  "wifi":         {"interval": "30s",   "settings": {"backend": "iwd"}}
}`

func losConfig(tb testing.TB) config.Config {
	tb.Helper()
	// NewFromJSON falls back to defaults on bad JSON, so check it here.
	if err := json.Unmarshal([]byte(losConfigJSON), &config.Config{}); err != nil {
		tb.Fatalf("unmarshal los config: %v", err)
	}
	return config.NewFromJSON([]byte(losConfigJSON))
}

// ---------------------------------------------------------------------------
// Micro benchmarks
// ---------------------------------------------------------------------------

func benchPoller(b *testing.B, p v1.Getter) {
	if _, err := p(); err != nil {
		skipf(b, "%v", err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		v, err := p()
		if err != nil {
			b.Fatal(err)
		}
		_ = v.String()
	}
}

// BenchmarkPoller measures one poll + String() for each field, using the los
// settings. Results depend on the host's hardware (sysfs) and services
// (pipewire, iwd); unavailable fields are skipped.
//
// These are v1's getters. v2 polls the same ones for every field here but wifi
// (see BenchmarkWifi), and volume when its backend is event-driven.
func BenchmarkPoller(b *testing.B) {
	c := losConfig(b)
	b.Run("clock", func(b *testing.B) { benchPoller(b, clock.NewGetter(c.Clock.Settings)) })
	b.Run("volume", func(b *testing.B) { benchPoller(b, volume.NewGetter(c.Volume.Settings)) })
	b.Run("fans", func(b *testing.B) { benchPoller(b, fans.NewGetter(c.Fans.Settings)) })
	b.Run("temperatures", func(b *testing.B) { benchPoller(b, temperatures.NewGetter(c.Temperatures.Settings)) })
	b.Run("battery", func(b *testing.B) { benchPoller(b, battery.NewGetter(c.Battery.Settings)) })
	b.Run("brightness", func(b *testing.B) { benchPoller(b, brightness.NewGetter(c.Brightness.Settings)) })
	b.Run("wifi", func(b *testing.B) { benchPoller(b, wifi.NewGetter(c.Wifi.Settings)) })
}

// skipf skips b, and says why: without -v, go test drops the skip's message.
func skipf(b *testing.B, format string, args ...any) {
	b.Helper()
	fmt.Fprintf(os.Stderr, "skip %s: %s\n", b.Name(), fmt.Sprintf(format, args...))
	b.SkipNow()
}

// BenchmarkVolume measures one volume read with each backend. Both
// implementations read pipewire and pulseaudio the same way, the others are
// v2's. pipewire-socket isn't here as it never reads: PipeWire sends the volume.
func BenchmarkVolume(b *testing.B) {
	for _, backend := range []string{
		volume.BackendPipewire,
		volume.BackendPulseAudio,
		volume.BackendPulseAudioDBus,
		volume.BackendPulseAudioSocket,
	} {
		b.Run("backend="+backend, func(b *testing.B) {
			benchProvider(b, volume.New(time.Nanosecond, volume.Args{Backend: backend}))
		})
	}
}

// BenchmarkWifi measures one wifi read. v1's poller connects to D-Bus for every
// read, v2 re-reads over the connection it keeps.
func BenchmarkWifi(b *testing.B) {
	for _, backend := range []string{wifi.BackendIwd, wifi.BackendNetworkManager} {
		args := wifi.Args{Backend: backend}
		b.Run("impl=v1/backend="+backend, func(b *testing.B) { benchPoller(b, wifi.NewGetter(args)) })
		b.Run("impl=v2/backend="+backend, func(b *testing.B) { benchProvider(b, wifi.New(time.Nanosecond, args)) })
	}
}

// benchProvider measures one emit + String() of a provider that emits nonstop:
// its interval should be 1ns, so that the next read is always due.
// The first emit includes connecting, so it's not measured.
func benchProvider(b *testing.B, p v2.Provider) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var failed error
	n := -1
	b.ReportAllocs()
	p(ctx, func(v fmt.Stringer, err error) {
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			failed = err
			cancel()
			return
		}
		_ = v.String()
		n++
		switch n {
		case 0:
			b.ResetTimer()
		case b.N:
			b.StopTimer()
			cancel()
		}
	})
	if failed != nil && n < 0 {
		skipf(b, "%v", failed)
	}
	if failed != nil {
		b.Fatal(failed)
	}
}

// The packages' value types are unexported, so rendering benchmarks use
// stand-ins that format the same way.
type (
	text struct {
		format string
		args   []any
	}
	stamp time.Time
)

func (t text) String() string  { return fmt.Sprintf(t.format, t.args...) }
func (s stamp) String() string { return time.Time(s).Format(clock.LayoutDefault) }

var benchTime = time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)

func benchValues() map[dwmbar.Kind]fmt.Stringer {
	return map[dwmbar.Kind]fmt.Stringer{
		dwmbar.KindVolume:       text{"vol: %.0f%%", []any{55.0}},
		dwmbar.KindBrightness:   text{"bright: %.0f%%", []any{40.0}},
		dwmbar.KindFans:         text{"rpm: %d %d", []any{2400, 0}},
		dwmbar.KindTemperatures: text{"temps(avg): %.2f°C", []any{48.25}},
		dwmbar.KindWifi:         text{"wifi(%s): %s", []any{"wlan0", "home"}},
		dwmbar.KindBattery:      text{"battery(%s): %d%%", []any{"discharging", 80}},
		dwmbar.KindClock:        stamp(benchTime),
	}
}

func benchBar(display []dwmbar.Kind) v1.Bar {
	bar := v1.Bar{Title: "bench@host", Values: v1.Init(display)}
	for k, v := range benchValues() {
		bar.Values.Update(dwmbar.Field{Kind: k, Value: v})
	}
	return bar
}

// BenchmarkRender measures the main loop's per-update work:
// States.Set + Bar.String with all los fields populated.
// v1 only: v2 renders inside v2.Run, see BenchmarkRun.
func BenchmarkRender(b *testing.B) {
	bar := benchBar(losConfig(b).DisplayOrder())

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bar.Values.Update(dwmbar.Field{
			Kind:  dwmbar.KindClock,
			Value: stamp(benchTime.Add(time.Duration(i) * time.Minute)),
		})
		_ = bar.String()
	}
}

// BenchmarkRun measures the run path: one value from a field's goroutine through
// the channel, dedup, rendering and output, with all los fields populated.
//
//	value=new   the value differs from the last one, so the bar is printed
//	value=same  nothing to print. v1 drops it before the channel, v2 after
//	            rendering the bar. Most polls are like this
func BenchmarkRun(b *testing.B) {
	display := losConfig(b).DisplayOrder()
	for _, bc := range []struct {
		name   string
		values [2]fmt.Stringer // emitted in turns, starting with the second
	}{
		{"value=new", [2]fmt.Stringer{text{"vol: %.0f%%", []any{55.0}}, text{"vol: %.0f%%", []any{56.0}}}},
		{"value=same", [2]fmt.Stringer{text{"vol: %.0f%%", []any{55.0}}, text{"vol: %.0f%%", []any{55.0}}}},
	} {
		b.Run("impl=v1/"+bc.name, func(b *testing.B) { benchRunV1(b, display, bc.values) })
		b.Run("impl=v2/"+bc.name, func(b *testing.B) { benchRunV2(b, display, bc.values) })
	}
}

// benchRunV1 copies dwmbar.Poll, without its sleep, and run from cmd/dwmbar:
// neither can be stopped, and run can't be imported. Keep it in sync with them.
func benchRunV1(b *testing.B, display []dwmbar.Kind, values [2]fmt.Stringer) {
	bar := benchBar(display)
	updates := make(chan dwmbar.Field, len(display)+1)

	b.ReportAllocs()
	b.ResetTimer()
	go func() { // dwmbar.Poll
		defer close(updates)
		last := values[0].String()
		for i := 1; i <= b.N; i++ {
			v := values[i%2]
			if s := v.String(); s != last {
				updates <- dwmbar.Field{Kind: dwmbar.KindVolume, Value: v}
				last = s
			}
		}
	}()
	lastOutput := ""
	for update := range updates { // run
		bar.Values.Update(update)
		output := bar.String()
		if output == lastOutput {
			continue
		}
		io.Discard.Write([]byte(output))
		lastOutput = output
	}
}

// benchRunV2 runs the real v2.Run with fake providers.
func benchRunV2(b *testing.B, display []dwmbar.Kind, values [2]fmt.Stringer) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	out := &fullBarWriter{full: make(chan struct{})}

	fixed := benchValues()
	slots := make([]v2.Slot, len(display))
	for i, k := range display {
		slots[i] = v2.Slot{Kind: k, Provider: func(ctx context.Context, emit v2.Emit) {
			emit(fixed[k], nil)
			<-ctx.Done()
		}}
		if k == dwmbar.KindVolume {
			slots[i].Provider = func(_ context.Context, emit v2.Emit) {
				emit(values[0], nil)
				<-out.full // wait for the other fields
				b.ResetTimer()
				for i := 1; i <= b.N; i++ {
					emit(values[i%2], nil)
				}
				b.StopTimer()
				cancel()
			}
		}
	}
	layouts := make(chan v2.Layout, 1)
	layouts <- v2.Layout{Title: "bench@host", Slots: slots}
	close(layouts) // no reloads, like the los config

	b.ReportAllocs()
	v2.Run(ctx, out, layouts)
}

// fullBarWriter discards lines, and closes full at the first one
// where every field has a value.
type fullBarWriter struct {
	full chan struct{}
	done bool
}

func (w *fullBarWriter) Write(p []byte) (int, error) {
	if !w.done && len(badFields(string(p))) == 0 {
		w.done = true
		close(w.full)
	}
	return len(p), nil
}

// ---------------------------------------------------------------------------
// Whole-process benchmark
// ---------------------------------------------------------------------------

// Tunables (env):
//
//	DWMBAR_BENCH_DURATION  measured window per run (default 30s)
//	DWMBAR_BENCH_WARMUP    ignored startup window per run (default 3s)
//	DWMBAR_BENCH_BIN       use this prebuilt v1 binary instead of building one
//	DWMBAR_BENCH_BIN2      same, for v2
//	DWMBAR_BENCH_VOLUME_CHANGES  set to 1 to run BenchmarkProcessVolumeChanges
func envDuration(b *testing.B, key string, def time.Duration) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		b.Fatalf("%s: %v", key, err)
	}
	return d
}

// BenchmarkProcess runs the real binaries and reports steady-state resource
// usage, normalized per minute of wall-clock time.
//
// It runs once for each volume backend that works on this host.
// volume=pipewire is the los config as is: both implementations poll by running
// wpctl, so the difference is the run path and wifi. The others only change the
// volume's config. v1 has no event-driven backends.
//
//	self-cpu-ms/min   CPU time of dwmbar itself (all threads, ns precision)
//	child-cpu-ms/min  CPU time of reaped children (wpctl), 10ms tick precision
//	total-cpu-ms/min  sum of both
//	wakeups/min       voluntary context switches, all threads (≈ CPU wakeups)
//	preempts/min      involuntary context switches, all threads
//	minflt/min        minor page faults of dwmbar itself
//	gc/min            GC cycles (GODEBUG=gctrace=1)
//	updates/min       lines written to stdout (sanity check, should match)
//	rss-KB, hwm-KB    VmRSS at end of window, peak VmHWM
//	threads           OS threads at end of window
func BenchmarkProcess(b *testing.B) {
	if testing.Short() {
		b.Skip("skipping process benchmark in -short mode")
	}
	benchVolumeBackends(b, 0)
}

// BenchmarkProcessVolumeChanges is BenchmarkProcess while the volume changes 10
// times a second, like when dragging a slider: the worst case for event-driven
// backends. It moves the real default sink's volume down by up to 2% and back, so
// it only runs when asked to.
func BenchmarkProcessVolumeChanges(b *testing.B) {
	if os.Getenv("DWMBAR_BENCH_VOLUME_CHANGES") != "1" {
		b.Skip("DWMBAR_BENCH_VOLUME_CHANGES is not 1")
	}
	stop := changeVolume(b)
	defer stop()
	// Polling every 200ms shows up to 300. Far fewer: the sink ignores wpctl.
	benchVolumeBackends(b, 60)
}

// benchVolumeBackends fails a backend with fewer than minUpdates updates/min.
func benchVolumeBackends(b *testing.B, minUpdates float64) {
	v1Bin := benchBinary(b, "DWMBAR_BENCH_BIN", "./cmd/dwmbar")
	v2Bin := benchBinary(b, "DWMBAR_BENCH_BIN2", "./cmd/dwmbar2")
	for _, bc := range []struct{ impl, bin, backend string }{
		{"v1", v1Bin, volume.BackendPipewire},
		{"v2", v2Bin, volume.BackendPipewire},
		{"v2", v2Bin, volume.BackendPipewireSocket},
		{"v2", v2Bin, volume.BackendPulseAudioSocket},
		{"v2", v2Bin, volume.BackendPulseAudioDBus},
		{"v1", v1Bin, volume.BackendPulseAudio},
		{"v2", v2Bin, volume.BackendPulseAudio},
	} {
		b.Run("impl="+bc.impl+"/volume="+bc.backend, func(b *testing.B) {
			if err := tryVolume(bc.backend); err != nil {
				skipf(b, "%v", err)
			}
			benchProcess(b, bc.bin, volumeConfigJSON(bc.backend), minUpdates)
		})
	}
}

// volumeConfigJSON is the los config with another volume backend.
func volumeConfigJSON(backend string) string {
	conf := strings.Replace(losConfigJSON, `"pipewire"`, `"`+backend+`"`, 1)
	switch backend {
	case volume.BackendPulseAudioSocket, volume.BackendPulseAudioDBus:
		// The interval is these backends' heartbeat: at los's 200ms, they'd poll.
		conf = strings.Replace(conf, `"200ms"`, `"30s"`, 1)
	}
	return conf
}

// tryVolume returns nil once backend gives a volume, or why it doesn't.
// v1's backends are in v2 too, with the same getters.
func tryVolume(backend string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	err := errors.New("no volume after 3s")
	volume.New(time.Second, volume.Args{Backend: backend})(ctx, func(_ fmt.Stringer, e error) {
		if ctx.Err() != nil {
			return
		}
		err = e
		if e == nil {
			cancel()
		}
	})
	return err
}

// changeVolume changes the default sink's volume every 100ms until stop is
// called, which restores it. It never goes above the current volume. It cycles
// through 3 levels: with 2, polling every 200ms could always read the same one.
func changeVolume(b *testing.B) (stop func()) {
	b.Helper()
	out, err := exec.Command("wpctl", "get-volume", "@DEFAULT_SINK@").Output()
	if err != nil {
		skipf(b, "wpctl get-volume: %v", err)
	}
	f := strings.Fields(string(out)) // Volume: 0.50 [MUTED]
	if len(f) < 2 {
		b.Fatalf("unexpected wpctl output: %q", out)
	}
	current, err := strconv.ParseFloat(f[1], 64)
	if err != nil {
		b.Fatal(err)
	}
	if current < 0.02 {
		skipf(b, "the volume is below 2%%, raise it first")
	}
	set := func(v float64) error {
		return exec.Command("wpctl", "set-volume", "@DEFAULT_SINK@", strconv.FormatFloat(v, 'f', 2, 64)).Run()
	}

	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for i := 0; ; i++ {
			select {
			case <-done:
				return
			case <-tick.C:
			}
			if err := set(current - 0.01*float64((i+1)%3)); err != nil {
				b.Errorf("wpctl set-volume: %v", err)
				return
			}
		}
	}()
	return func() {
		close(done)
		<-stopped
		if err := set(current); err != nil {
			b.Errorf("restore volume %.2f: %v", current, err)
		}
	}
}

func benchProcess(b *testing.B, bin, configJSON string, minUpdates float64) {
	warmup := envDuration(b, "DWMBAR_BENCH_WARMUP", 3*time.Second)
	window := envDuration(b, "DWMBAR_BENCH_DURATION", 30*time.Second)
	if info, err := buildinfo.ReadFile(bin); err == nil {
		b.Logf("binary %s built with %s (test binary: %s)", bin, info.GoVersion, runtime.Version())
	}

	home := b.TempDir()
	confPath := filepath.Join(home, config.ConfigLocationDefault)
	if err := os.MkdirAll(filepath.Dir(confPath), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(confPath, []byte(configJSON), 0o644); err != nil {
		b.Fatal(err)
	}

	var sum metrics
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sum.add(runProcess(b, bin, home, warmup, window))
	}
	b.StopTimer()
	if got := sum.updates / float64(b.N); got < minUpdates {
		b.Fatalf("%.0f updates/min, want at least %.0f: the volume changes don't reach the bar", got, minUpdates)
	}
	sum.report(b, b.N)
}

// benchBinary returns the binary at env, or builds pkg if it's not set.
func benchBinary(b *testing.B, env, pkg string) string {
	b.Helper()
	if bin := os.Getenv(env); bin != "" {
		return bin
	}
	return buildBinary(b, pkg)
}

func buildBinary(b *testing.B, pkg string) string {
	b.Helper()
	// Prefer the go command of the toolchain that built this test binary,
	// so GOTOOLCHAIN=goX.Y.Z applies to dwmbar too.
	gocmd := "go"
	if root := runtime.GOROOT(); root != "" {
		if p := filepath.Join(root, "bin", "go"); fileExists(p) {
			gocmd = p
		}
	}
	out := filepath.Join(b.TempDir(), filepath.Base(pkg))
	cmd := exec.Command(gocmd, "build", "-trimpath", "-o", out, pkg)
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		b.Fatalf("go build %s: %v", pkg, err)
	}
	return out
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

type metrics struct {
	selfCPU, childCPU, total float64
	wakeups, preempts        float64
	minflt, gc, updates      float64
	rss, hwm, threads        float64
}

func (m *metrics) add(o metrics) {
	m.selfCPU += o.selfCPU
	m.childCPU += o.childCPU
	m.total += o.total
	m.wakeups += o.wakeups
	m.preempts += o.preempts
	m.minflt += o.minflt
	m.gc += o.gc
	m.updates += o.updates
	m.rss += o.rss
	m.hwm += o.hwm
	m.threads += o.threads
}

func (m metrics) report(b *testing.B, n int) {
	d := float64(n)
	b.ReportMetric(m.selfCPU/d, "self-cpu-ms/min")
	b.ReportMetric(m.childCPU/d, "child-cpu-ms/min")
	b.ReportMetric(m.total/d, "total-cpu-ms/min")
	b.ReportMetric(m.wakeups/d, "wakeups/min")
	b.ReportMetric(m.preempts/d, "preempts/min")
	b.ReportMetric(m.minflt/d, "minflt/min")
	b.ReportMetric(m.gc/d, "gc/min")
	b.ReportMetric(m.updates/d, "updates/min")
	b.ReportMetric(m.rss/d, "rss-KB")
	b.ReportMetric(m.hwm/d, "hwm-KB")
	b.ReportMetric(m.threads/d, "threads")
}

func runProcess(b *testing.B, bin, home string, warmup, window time.Duration) metrics {
	b.Helper()
	stdout := &lineCounter{}
	stderr := &lineCounter{prefix: "gc "}
	cmd := exec.Command(bin, "bench@host")
	cmd.Env = append(os.Environ(), "HOME="+home, config.ConfigLocationEnv+"=", "GODEBUG=gctrace=1")
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		b.Fatalf("start: %v", err)
	}
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		_ = cmd.Wait()
	}()
	pid := cmd.Process.Pid

	time.Sleep(warmup)
	s0, err := sample(pid, stdout, stderr)
	if err != nil {
		b.Fatalf("sample at warmup (did dwmbar exit early?): %v\nstderr tail:\n%s", err, stderr.tail())
	}
	time.Sleep(window)
	s1, err := sample(pid, stdout, stderr)
	if err != nil {
		b.Fatalf("sample at end (did dwmbar exit early?): %v\nstderr tail:\n%s", err, stderr.tail())
	}
	if bad := badFields(stdout.tail()); len(bad) > 0 {
		b.Logf("WARNING: fields without a value, results may not be comparable: %s", strings.Join(bad, ", "))
	}

	perMin := float64(time.Minute) / float64(s1.at.Sub(s0.at))
	self := float64(s1.selfCPUns-s0.selfCPUns) / 1e6 * perMin
	child := float64(s1.childTicks-s0.childTicks) * tickMs * perMin
	return metrics{
		selfCPU:  self,
		childCPU: child,
		total:    self + child,
		wakeups:  float64(s1.vctx-s0.vctx) * perMin,
		preempts: float64(s1.nvctx-s0.nvctx) * perMin,
		minflt:   float64(s1.minflt-s0.minflt) * perMin,
		gc:       float64(s1.gcs-s0.gcs) * perMin,
		updates:  float64(s1.lines-s0.lines) * perMin,
		rss:      float64(s1.rssKB),
		hwm:      float64(s1.hwmKB),
		threads:  float64(s1.threads),
	}
}

// badFields returns the kinds that show an error or no value in the last line of
// out. It leaves out the line itself: it has the wifi's SSID, and results get shared.
func badFields(out string) []string {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	var bad []string
	for i, f := range strings.Split(lines[len(lines)-1], " | ") {
		if i == 0 {
			continue // title
		}
		if f == "initializing ..." {
			bad = append(bad, f)
		}
		for _, k := range dwmbar.Kinds() {
			if strings.HasPrefix(f, k.String()+": ") { // see dwmbar.Field.String
				bad = append(bad, k.String())
			}
		}
	}
	return bad
}

// tickMs is the duration of one USER_HZ clock tick (100 Hz on all mainstream
// Linux configs), used for /proc/<pid>/stat cutime/cstime.
const tickMs = 10.0

type procSample struct {
	at          time.Time
	selfCPUns   int64
	childTicks  int64
	minflt      int64
	vctx, nvctx int64
	rssKB       int64
	hwmKB       int64
	threads     int64
	lines, gcs  int64
}

func sample(pid int, stdout, stderr *lineCounter) (procSample, error) {
	s := procSample{at: time.Now()}
	s.lines, _ = stdout.counts()
	_, s.gcs = stderr.counts()

	statFields, err := readStat(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return s, err
	}
	// Field numbers per proc(5); statFields[0] is field 3.
	field := func(n int) int64 {
		v, _ := strconv.ParseInt(statFields[n-3], 10, 64)
		return v
	}
	s.minflt = field(10)
	s.childTicks = field(16) + field(17)
	s.threads = field(20)

	status, err := readKV(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return s, err
	}
	s.rssKB = firstInt(status["VmRSS"])
	s.hwmKB = firstInt(status["VmHWM"])

	tasks, err := os.ReadDir(fmt.Sprintf("/proc/%d/task", pid))
	if err != nil {
		return s, err
	}
	useSchedstat := true
	for _, t := range tasks {
		dir := fmt.Sprintf("/proc/%d/task/%s", pid, t.Name())
		if useSchedstat {
			raw, err := os.ReadFile(dir + "/schedstat")
			if err == nil {
				s.selfCPUns += firstInt(string(raw))
			} else {
				useSchedstat = false
			}
		}
		ts, err := readKV(dir + "/status")
		if err != nil {
			continue // thread exited between ReadDir and here
		}
		s.vctx += firstInt(ts["voluntary_ctxt_switches"])
		s.nvctx += firstInt(ts["nonvoluntary_ctxt_switches"])
	}
	if !useSchedstat {
		// Kernel without schedstat: fall back to tick-precision utime+stime.
		s.selfCPUns = int64(float64(field(14)+field(15)) * tickMs * 1e6)
	}
	return s, nil
}

func readStat(path string) ([]string, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	i := bytes.LastIndexByte(raw, ')')
	if i < 0 {
		return nil, fmt.Errorf("malformed %s", path)
	}
	f := strings.Fields(string(raw[i+1:]))
	if len(f) < 18 {
		return nil, fmt.Errorf("short %s", path)
	}
	return f, nil
}

func readKV(path string) (map[string]string, error) {
	fd, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer fd.Close()
	m := make(map[string]string)
	sc := bufio.NewScanner(fd)
	for sc.Scan() {
		k, v, ok := strings.Cut(sc.Text(), ":")
		if ok {
			m[k] = strings.TrimSpace(v)
		}
	}
	return m, sc.Err()
}

func firstInt(s string) int64 {
	f := strings.Fields(s)
	if len(f) == 0 {
		return 0
	}
	v, _ := strconv.ParseInt(f[0], 10, 64)
	return v
}

// lineCounter counts lines written to it, and lines starting with prefix.
// It keeps a short tail of output for error messages.
type lineCounter struct {
	prefix string

	mu      sync.Mutex
	lines   int64
	matched int64
	head    []byte
	last    []byte
}

func (w *lineCounter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, c := range p {
		if c == '\n' {
			w.lines++
			if w.prefix != "" && string(w.head) == w.prefix {
				w.matched++
			}
			w.head = w.head[:0]
			continue
		}
		if len(w.head) < len(w.prefix) {
			w.head = append(w.head, c)
		}
	}
	w.last = append(w.last, p...)
	if len(w.last) > 4096 {
		w.last = append(w.last[:0], w.last[len(w.last)-4096:]...)
	}
	return len(p), nil
}

func (w *lineCounter) counts() (lines, matched int64) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.lines, w.matched
}

func (w *lineCounter) tail() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.last)
}

//go:build linux

package main

// Benchmarks for comparing dwmbar builds (e.g. Go toolchain upgrades).
//
// Two kinds of benchmarks live here:
//
//   - BenchmarkPoller/*, BenchmarkRender: in-process micro benchmarks of the
//     hot paths (one poll + String() per op). Run with -benchmem.
//
//   - BenchmarkProcess: builds the real binary, runs it with the los config
//     (modules/homev4/sway/dwmbar.nix) for a fixed wall-clock window, and
//     reports steady-state CPU, wakeups, page faults, GC cycles and RSS read
//     from /proc. This is the one that tracks battery impact.
//     Run with -benchtime=1x and -count=N.
//
// See README.md for the comparison recipe.

import (
	"bufio"
	"bytes"
	"debug/buildinfo"
	"encoding/json"
	"fmt"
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
)

// losConfigJSON mirrors dwmbarConfig in los modules/homev4/sway/dwmbar.nix,
// with the volume backend switched from "pipewire" (wpctl) to "pulseaudio"
// (pulse socket, served by pipewire-pulse on los).
const losConfigJSON = `{
  "clock":        {"interval": "1s",    "settings": {"layout": "Monday, Jan 02 > 15:04"}},
  "volume":       {"interval": "200ms", "settings": {"backend": "pulseaudio"}},
  "fans":         {"interval": "1s",    "settings": {"cache": true, "limit": 2}},
  "temperatures": {"interval": "5s",    "settings": {"cache": true, "merge": true}},
  "battery":      {"interval": "5s",    "settings": {"cache": true}},
  "brightness":   {"interval": "500ms", "settings": {"cache": true}},
  "wifi":         {"interval": "30s",   "settings": {"backend": "iwd"}}
}`

func losConfig(tb testing.TB) config {
	tb.Helper()
	var c config
	if err := json.Unmarshal([]byte(losConfigJSON), &c); err != nil {
		tb.Fatalf("unmarshal los config: %v", err)
	}
	return overrideEmpty(c)
}

// ---------------------------------------------------------------------------
// Micro benchmarks
// ---------------------------------------------------------------------------

func benchPoller[T fmt.Stringer](b *testing.B, p poller[T]) {
	if _, err := p(); err != nil {
		b.Skipf("poller unavailable on this host: %v", err)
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
func BenchmarkPoller(b *testing.B) {
	c := losConfig(b)
	b.Run("clock", func(b *testing.B) { benchPoller(b, pollClock(c.Clock.Settings)) })
	b.Run("volume", func(b *testing.B) { benchPoller(b, pollVolume(c.Volume.Settings)) }) // wpctl
	b.Run("volume-pulse", benchVolumePulse)
	b.Run("fans", func(b *testing.B) { benchPoller(b, pollFans(c.Fans.Settings)) })
	b.Run("temperatures", func(b *testing.B) { benchPoller(b, pollTemperatures(c.Temperatures.Settings)) })
	b.Run("battery", func(b *testing.B) { benchPoller(b, pollBattery(c.Battery.Settings)) })
	b.Run("brightness", func(b *testing.B) { benchPoller(b, pollBrightness(c.Brightness.Settings)) })
	b.Run("wifi", func(b *testing.B) { benchPoller(b, pollWifi(c.Wifi.Settings)) })
}

// benchVolumePulse measures one volume query over an open pulse connection,
// which is what the pulse watcher does per sink/server event.
func benchVolumePulse(b *testing.B) {
	c, conn, err := connectPulse()
	if err != nil {
		b.Skipf("pulse server unavailable on this host: %v", err)
	}
	defer conn.Close()
	benchPoller(b, func() (volume, error) { return getVolumePulse(c) })
}

// BenchmarkRender measures the main loop's per-update work:
// states.set + bar.String with all los fields populated.
func BenchmarkRender(b *testing.B) {
	c := losConfig(b)
	display := c.displayOrder()
	bb := bar{title: "bench@host", values: newStates(display)}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	bb.values.set(field{kind: kindVolume, value: volume{percent: 55}})
	bb.values.set(field{kind: kindBrightness, value: brightness{value: 400, max: 1000}})
	bb.values.set(field{kind: kindFans, value: fans{rpms: []uint32{2400, 0}}})
	bb.values.set(field{kind: kindTemperatures, value: temperature{temps: []int{45, 47, 52, 49}, merge: true}})
	bb.values.set(field{kind: kindWifi, value: wifi{iface: "wlan0", ssid: "home", connected: true}})
	bb.values.set(field{kind: kindBattery, value: battery{percentage: 80, status: "discharging"}})

	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		bb.values.set(field{kind: kindClock, value: clock{now: now.Add(time.Duration(i) * time.Minute), layout: defaultClockLayout}})
		_ = bb.String()
	}
}

// ---------------------------------------------------------------------------
// Whole-process benchmark
// ---------------------------------------------------------------------------

// Tunables (env):
//
//	DWMBAR_BENCH_DURATION  measured window per run (default 30s)
//	DWMBAR_BENCH_WARMUP    ignored startup window per run (default 3s)
//	DWMBAR_BENCH_BIN       use this prebuilt binary instead of building one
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

// BenchmarkProcess runs the real dwmbar binary with the los config and reports
// steady-state resource usage, normalized per minute of wall-clock time:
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
	warmup := envDuration(b, "DWMBAR_BENCH_WARMUP", 3*time.Second)
	window := envDuration(b, "DWMBAR_BENCH_DURATION", 30*time.Second)

	bin := os.Getenv("DWMBAR_BENCH_BIN")
	if bin == "" {
		bin = buildBinary(b)
	}
	if info, err := buildinfo.ReadFile(bin); err == nil {
		b.Logf("binary %s built with %s (test binary: %s)", bin, info.GoVersion, runtime.Version())
	}

	home := b.TempDir()
	confDir := filepath.Join(home, filepath.Dir(configLocation))
	if err := os.MkdirAll(confDir, 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, configLocation), []byte(losConfigJSON), 0o644); err != nil {
		b.Fatal(err)
	}

	var sum metrics
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sum.add(runProcess(b, bin, home, warmup, window))
	}
	b.StopTimer()
	sum.report(b, b.N)
}

func buildBinary(b *testing.B) string {
	b.Helper()
	// Prefer the go command of the toolchain that built this test binary,
	// so GOTOOLCHAIN=goX.Y.Z applies to dwmbar too.
	gocmd := "go"
	if root := runtime.GOROOT(); root != "" {
		if p := filepath.Join(root, "bin", "go"); fileExists(p) {
			gocmd = p
		}
	}
	out := filepath.Join(b.TempDir(), "dwmbar")
	cmd := exec.Command(gocmd, "build", "-trimpath", "-o", out, ".")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		b.Fatalf("go build: %v", err)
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
	cmd.Env = append(os.Environ(), "HOME="+home, "GODEBUG=gctrace=1")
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

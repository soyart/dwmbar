# dwmbar

dwmbar is a Go status bar program with configuration support.

It aims to be more power efficient than the [original shell script](https://gitlab.com/artnoi/unix/-/blob/544bb48ac5b6278cda88f6e5af87e086a867cfdf/dotfiles/linux/.config/dwm/dwmbar.sh).

Compared to the shell version, the new dwmbar produces way less page faults,
and forks much less children when poll intervals match.

However, it consumers more *idle* memory than the shell version.

## Programs

### dwmbar

Classic version of dwmbar, using [v1 engine building blocks](/engine/v1/).

It's a simple, stupid version of the bar, aimed toward "poller" implementation.

No config reload support.

### dwmbar2

Latest version of dwmbar, using [v2 engine building blocks](/engine/v2/).

Has support for live reload, context propagation for graceful shutdown, and better support live updates ("watchers") compared to v1.

Due to better live update mechanisms, it supports more backends, such as different volume providers (e.g. `pulseaudio`, `pulseaudio-dbus`, `pulseaudio-socket`, `pipewire-socket`).

### dwmbar-config-example

Prints default JSON config to stdout.

## Benchmarks (Linux only)

`bench_linux_test.go` runs with the los config (`modules/homev4/sway/dwmbar.nix`).
It covers both implementations: v1 (`cmd/dwmbar`) and v2 (`cmd/dwmbar2`).

- `BenchmarkPoller/*`: one poll plus `String()` per op. v2 polls with the same
  getters, except for wifi. Fields the host can't provide are skipped.
- `BenchmarkVolume`: one volume read with each backend. `pipewire-socket` isn't here,
  as PipeWire sends it the volume.
- `BenchmarkWifi`: one wifi read. v1 connects to D-Bus every time, v2 keeps a connection.
- `BenchmarkRender`: v1's rendering alone.
- `BenchmarkRun`: the run path, from a field's goroutine to the printed line.
  `value=new` prints, `value=same` is a poll that found no change.
- `BenchmarkProcess`: builds and runs the real binaries for a fixed window, then reads
  steady-state usage from `/proc`, per minute: self/child/total CPU ms, wakeups
  (voluntary context switches), preemptions, minor faults, GC cycles, updates,
  plus RSS/HWM and thread count. This one tracks battery impact. It runs
  once for each volume backend.
- `BenchmarkProcessVolumeChanges`: the same, while the volume changes 10 times a
  second. It moves your real volume down by up to 2% and back, so it only runs with
  `DWMBAR_BENCH_VOLUME_CHANGES=1`.

Backends that don't work on the host are skipped, with the reason printed. With
PipeWire, expect that for `pulseaudio` and `pulseaudio-dbus`: it has no D-Bus API.

Run them in a real graphical session, so pipewire (`wpctl`) and iwd are reachable.
Close noisy apps, and run one benchmark at a time. Plug in with a full battery, and
keep the same power profile for all runs: the clock speed changes the CPU times.

Compare v1 and v2. Use the same Go version for every run you compare: set
`GOTOOLCHAIN` to pin one, such as `go1.26.8` to compare with the results in PR #3.

```sh
go test -run '^$' -bench 'Poller|Volume$|Wifi|Render|Run' -benchmem -count 10 | tee micro.txt
go test -run '^$' -bench 'Process$' -benchtime 1x -count 6 -timeout 0 | tee proc.txt
DWMBAR_BENCH_VOLUME_CHANGES=1 go test -run '^$' -bench VolumeChanges -benchtime 1x -count 6 -timeout 0 | tee changes.txt

go run golang.org/x/perf/cmd/benchstat@latest -filter '/impl:(v1 OR v2)' -col /impl micro.txt
go run golang.org/x/perf/cmd/benchstat@latest -filter .name:Volume -col /backend micro.txt
go run golang.org/x/perf/cmd/benchstat@latest -col /impl,/volume proc.txt
go run golang.org/x/perf/cmd/benchstat@latest -col /impl,/volume changes.txt
```

To compare two commits or toolchains instead, save each one's output to its own
file, and run `benchstat old.txt new.txt`.

`BenchmarkProcess` warns about fields that had no value at the end of the window:
fix those first, or the results aren't comparable. Its `ns/op` is just the
wall-clock window. Ignore it.

Settings (env): `DWMBAR_BENCH_DURATION` (measured window, default `30s`),
`DWMBAR_BENCH_WARMUP` (default `3s`), and `DWMBAR_BENCH_BIN` / `DWMBAR_BENCH_BIN2`
(benchmark a prebuilt v1 / v2 binary, such as the Nix-built one, instead of building it).

# dwmbar

dwmbar is a Go status bar program with configuration support.

It aims to be more power efficient than the [original shell script](https://gitlab.com/artnoi/unix/-/blob/544bb48ac5b6278cda88f6e5af87e086a867cfdf/dotfiles/linux/.config/dwm/dwmbar.sh).

Compared to the shell version, the new dwmbar produces way less page faults,
and forks much less children when poll intervals match.

However, it consumers more *idle* memory than the shell version.

## Volume backends

`volume.settings.backend` picks how volume is read:

- `pulseaudio`: event-driven over the PulseAudio native socket
  (`$XDG_RUNTIME_DIR/pulse/native`, or `PULSE_SERVER`). Works with PulseAudio and with
  PipeWire's pulse server (pipewire-pulse, e.g. NixOS `services.pipewire.pulse.enable`).
  dwmbar keeps one connection open and re-reads the volume only when a sink or the default
  sink changes, plus a 30s heartbeat. `volume.interval` is not used.
- `pipewire`: runs `wpctl get-volume` every `volume.interval`.
- `auto` (default, or empty): `pulseaudio` if the socket is reachable at startup,
  otherwise `pipewire`.

## Benchmarks (Linux only)

`bench_linux_test.go` runs with the los config (`modules/homev4/sway/dwmbar.nix`).

- `BenchmarkPoller/*`, `BenchmarkRender`: in-process micro benchmarks (one poll
  plus `String()` per op). Fields the host can't provide are skipped.
- `BenchmarkProcess`: builds and runs the real binary for a fixed window, then reads
  steady-state usage from `/proc`, per minute: self/child/total CPU ms, wakeups
  (voluntary context switches), preemptions, minor faults, GC cycles, updates,
  plus RSS/HWM and thread count. This one tracks battery impact.

Run them in a real graphical session, so pipewire (`wpctl`) and iwd are reachable.
Close noisy apps, and plug in or keep the same power profile for both runs.

```sh
# Old: commit before the go.mod upgrade, built with Go 1.21
git checkout <commit-before-upgrade>
GOTOOLCHAIN=go1.21.13 go test -run '^$' -bench 'Poller|Render' -benchmem -count 10 | tee old-micro.txt
GOTOOLCHAIN=go1.21.13 go test -run '^$' -bench Process -benchtime 1x -count 6 -timeout 0 | tee old-proc.txt

# New: upgraded go.mod, built with Go >= 1.26
git checkout bench-go-upgrade
go test -run '^$' -bench 'Poller|Render' -benchmem -count 10 | tee new-micro.txt
go test -run '^$' -bench Process -benchtime 1x -count 6 -timeout 0 | tee new-proc.txt

go run golang.org/x/perf/cmd/benchstat@latest old-micro.txt new-micro.txt
go run golang.org/x/perf/cmd/benchstat@latest old-proc.txt new-proc.txt
```

Settings (env): `DWMBAR_BENCH_DURATION` (measured window, default `30s`),
`DWMBAR_BENCH_WARMUP` (default `3s`), and `DWMBAR_BENCH_BIN` (benchmark a prebuilt
binary, such as the Nix-built one, instead of building it).

In `BenchmarkProcess`, `ns/op` is just the wall-clock window. Ignore it.

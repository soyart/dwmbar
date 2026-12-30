# dwmbar

dwmbar is a Go status bar program with configuration support.

It aims to be more power efficient than the [original shell script](https://gitlab.com/artnoi/unix/-/blob/544bb48ac5b6278cda88f6e5af87e086a867cfdf/dotfiles/linux/.config/dwm/dwmbar.sh).

Compared to the shell version, the new dwmbar produces way less page faults,
and forks much less children when poll intervals match.

However, it might appear to consume more *idle* memory than the shell version
due to Go runtime up-front allocation.

## Programs

### dwmbar-help

Standalone help program. Standalone to keep main programs slim.

- `--example`, `-e`, `-o`, `-p`

	Prints default JSON config to stdout

- `--list-fields`, `-l`

	Lists known bar fields

If no flags are given, it prints long help message.

### dwmbar2

Latest version of dwmbar, using [v2 engine building blocks](/engine/v2/).

Has support for live reload, context propagation for graceful shutdown, and better support live updates ("watchers") compared to v1.

Due to better live update mechanisms, it supports more backends, such as different volume providers (e.g. `pulseaudio`, `pulseaudio-dbus`, `pulseaudio-socket`, `pipewire-socket`).

Run `dwmbar-help` to see how these backends can be configured.

### dwmbar

Classic version of dwmbar, using [v1 engine building blocks](/engine/v1/).

It's a simple, stupid version of the bar, aimed toward "poller" implementation.

The version simply does `sleep(interval)` after each poll (no time ticker).

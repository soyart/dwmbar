# dwmbar

dwmbar is a Go status bar program with configuration support.

It aims to be more power efficient than the [original shell script](https://gitlab.com/artnoi/unix/-/blob/544bb48ac5b6278cda88f6e5af87e086a867cfdf/dotfiles/linux/.config/dwm/dwmbar.sh).

Compared to the shell version, the new dwmbar produces way less page faults,
and forks much less children when poll intervals match.

However, it consumers more *idle* memory than the shell version.

## Programs

### dwmbar2

Latest version of dwmbar, using [v2 engine building blocks](/engine/v2/).

Has support for live reload, context propagation for graceful shutdown, and better support live updates ("watchers") compared to v1.

Due to better live update mechanisms, it supports more backends, such as different volume providers (e.g. `pulseaudio`, `pulseaudio-dbus`, `pulseaudio-socket`, `pipewire-socket`).

### dwmbar

Classic version of dwmbar, using [v1 engine building blocks](/engine/v1/).

It's a simple, stupid version of the bar, aimed toward "poller" implementation.

No config reload support.

### dwmbar-config-example

Prints default JSON config to stdout.

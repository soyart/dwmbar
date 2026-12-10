# Trying dwmbar on macOS

dwmbar targets Linux: fields read sysfs and the system D-Bus. On macOS you can
still build it, run `dwmbar2`, and exercise the engine: output, config reload
and shutdown. Fields that need Linux show an error instead of a value.

## Build and vet for the real target

```sh
GOOS=linux go build ./...
GOOS=linux go vet ./...
```

## Run with a throwaway HOME

dwmbar reads `$HOME/.config/dwmbar/config.json`. Point `HOME` at a temporary
directory so your own config stays untouched:

```sh
dir=$(mktemp -d)
mkdir -p "$dir/.config/dwmbar"
echo '{"title":"t","fields":["time"],"clock":{"interval":"1s","settings":{"layout":"15:04:05"}}}' \
  > "$dir/.config/dwmbar/config.json"
go build -o "$dir/dwmbar2" ./cmd/dwmbar2
HOME="$dir" "$dir/dwmbar2"   # one line per bar update; Ctrl-C to stop
```

Leave out `fields` to show every field.

## Check config reload

The config is re-read every 20s. Run in the background, change the file, and
look for the new title:

```sh
HOME="$dir" "$dir/dwmbar2" > "$dir/out.txt" 2>&1 &
pid=$!
sleep 25; grep -c initializing "$dir/out.txt"   # 1: no reload while the file is unchanged
sed -i '' 's/"title":"t"/"title":"CHANGED"/' "$dir/.config/dwmbar/config.json"
sleep 20; grep -m1 CHANGED "$dir/out.txt"        # the reloaded layout
```

## Check shutdown

swaybar stops the status command with SIGTERM, so it must exit promptly:

```sh
kill -TERM "$pid"; sleep 0.5
kill -0 "$pid" 2>/dev/null && echo "still running" || echo "exited"
```

## Test the engine without hardware

`v2.Run` takes any `io.Writer` and any `Provider`, so tests with fake providers
run anywhere:

```go
fake := func(v string) v2.Provider {
	return func(ctx context.Context, emit v2.Emit) {
		emit(str(v), nil) // str: a string type with a String method
		<-ctx.Done()
	}
}
```

Send `Layout`s on a channel to test reloads, and run with `go test -race`. The
test's writer and any fake `emit` must be safe for concurrent use.

## Needs Linux

The wifi sessions (system D-Bus with iwd or NetworkManager), pulse volume,
sysfs fields and swaybar itself can only be tested on a Linux machine.

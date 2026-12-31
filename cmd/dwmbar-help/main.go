package main

import (
	"bytes"
	"dwmbar"
	"dwmbar/config"
	"encoding/json"
	"fmt"
	"os"
)

func main() {
	args := os.Args
	arg := ""
	if len(args) > 1 {
		arg = args[1]
	}
	switch arg {
	case "--list-fields", "--list":
		b := new(bytes.Buffer)
		for _, s := range dwmbar.KindStrings(dwmbar.Kinds()) {
			fmt.Fprintln(b, s)
		}
		os.Stdout.Write(b.Bytes())
		os.Exit(0)

	case "--example", "-e", "-o", "-p": // Print example JSON config
		j, err := json.MarshalIndent(config.Default(), "", "\t")
		if err != nil {
			panic(err)
		}
		fmt.Fprintf(os.Stdout, "%s\n", j)
		os.Exit(0)

	case "--help", "-h":
		os.Stdout.WriteString(`dwmbar-help synopsis
--list    [-l]        List all known fields
--example [-e,-o,-p]  Print example JSON config
--help    [-h]        Show help for dwmbar-help (this message)

If no flags are given, dwmbar-help prints the long help message
`)
		os.Exit(0)
	}

	// Default mode is print long help message
	os.Stdout.WriteString(`dwmbar

The dwmbar project provides implementations of configurable text-based status bar with many fields and options.
The status bar is just a string, repeatedly updated with values from each field's "provider".

The dwmbar project provides 3 executables:
- dwmbar       The original Go dwmbar
- dwmbar2      Improved version of dwmbar, with live reload and enhanced "watcher" pattern support
- dwmbar-help  Standalone help program that can also print default config with --example or -e flag

Both dwmbar and dwmbar2 use the same JSON configuration, but behavior might be different.

The ordering of fields is configured with 'fields' key. If left empty, default layout is used.
Each field can also be configured with its own configuration, under its respective top-level config field.
For example, the 'clock' field can be configured with JSON key 'clock'.

Run 'dwmbar-help -e' for default JSON config.

Default configuration is ~/.config/dwmbar/config.json, but it can be overridden with env DWMBAR_CONFIG.
Below are some of the help info for each field.

`)
	config.PrintLongHelp(os.Stdout)
}

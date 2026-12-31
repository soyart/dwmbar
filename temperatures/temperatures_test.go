package temperatures_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"

	"dwmbar/temperatures"
)

func TestGetterPatterns(t *testing.T) {
	dir := t.TempDir()
	for name, text := range map[string]string{
		"cpu/temp1_input":  "40000\n",
		"cpu/temp2_input":  "50000\n",
		"disk/temp1_input": "30000\n",
		"off/temp1_input":  "",
	} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cpu := filepath.Join(dir, "cpu/temp*_input")
	disk := filepath.Join(dir, "disk/temp*_input")
	off := filepath.Join(dir, "off/temp*_input")

	tests := []struct {
		name     string
		patterns []string
		merge    bool
		expected string // empty means error
	}{
		{name: "one pattern", patterns: []string{cpu}, expected: "temps: cpus[0]:40 cpus[1]:50"},
		{name: "one pattern merged", patterns: []string{cpu}, merge: true, expected: "temps(avg): 45.0°C"},
		{name: "many patterns, in order", patterns: []string{disk, cpu}, expected: "temps: cpus[0]:30 cpus[1]:40 cpus[2]:50"},
		{name: "unreadable is skipped", patterns: []string{off, cpu}, expected: "temps: cpus[0]:40 cpus[1]:50"},
		{name: "only unreadable", patterns: []string{off}},
		{name: "no match", patterns: []string{filepath.Join(dir, "none*")}},
	}
	for _, tc := range tests {
		for _, cache := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				v, err := temperatures.NewGetter(t.Context(), temperatures.Args{
					Cache:    cache,
					Merge:    tc.merge,
					Patterns: tc.patterns,
				})()
				if tc.expected == "" {
					if err == nil {
						t.Fatalf("expected error, got '%s'", v)
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if v.String() != tc.expected {
					t.Errorf("got '%s', expected '%s'", v, tc.expected)
				}
			})
		}
	}
}

func TestGetterCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "temp1_input")
	write := func(text string) {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("40000\n")

	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		get := temperatures.NewGetter(ctx, temperatures.Args{Cache: true, Patterns: []string{path}})
		expect := func(expected string) {
			t.Helper()
			v, err := get()
			if err != nil {
				t.Fatal(err)
			}
			if v.String() != expected {
				t.Errorf("got '%s', expected '%s'", v, expected)
			}
		}

		expect("temps: cpus[0]:40")
		write("50000\n")
		expect("temps: cpus[0]:50")

		cancel()
		synctest.Wait()
		if v, err := get(); err == nil {
			t.Errorf("expected error after ctx is done, got '%s'", v)
		}
	})
}

package main

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/jfreymuth/pulse/proto"
)

func TestVolumeFromPulse(t *testing.T) {
	tests := []struct {
		name     string
		channels proto.ChannelVolumes
		muted    bool
		want     string
		wantErr  bool
	}{
		{name: "100% stereo", channels: proto.ChannelVolumes{0x10000, 0x10000}, want: "vol: 100%"},
		{name: "0%", channels: proto.ChannelVolumes{0, 0}, want: "vol: 0%"},
		{name: "50% mono", channels: proto.ChannelVolumes{0x8000}, want: "vol: 50%"},
		{name: "unbalanced averages", channels: proto.ChannelVolumes{0x10000, 0x8000}, want: "vol: 75%"},
		{name: "over-amplified", channels: proto.ChannelVolumes{0x18000, 0x18000}, want: "vol: 150%"},
		{name: "muted", channels: proto.ChannelVolumes{0x8000, 0x8000}, muted: true, want: "vol: 50% [MUTED]"},
		{name: "no channels", channels: nil, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v, err := volumeFromPulse(tt.channels, tt.muted)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %v", v)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := v.String(); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsVolumeEvent(t *testing.T) {
	tests := []struct {
		ev   proto.SubscriptionEventType
		want bool
	}{
		{proto.EventSink | proto.EventChange, true},
		{proto.EventSink | proto.EventNew, true},
		{proto.EventSink | proto.EventRemove, true},
		{proto.EventServer | proto.EventChange, true},
		{proto.EventSinkSinkInput | proto.EventChange, false},
		{proto.EventSource | proto.EventChange, false},
		{proto.EventCard | proto.EventChange, false},
	}
	for _, tt := range tests {
		if got := isVolumeEvent(tt.ev); got != tt.want {
			t.Errorf("isVolumeEvent(%#x) = %v, want %v", uint32(tt.ev), got, tt.want)
		}
	}
}

func TestIsPulseServerError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"server error", proto.Error(5), true},
		{"wrapped server error", fmt.Errorf("pulse sink info: %w", proto.Error(5)), true},
		{"timeout", fmt.Errorf("pulse server info: %w", context.DeadlineExceeded), false},
		{"other", errors.New("broken pipe"), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isPulseServerError(tt.err); got != tt.want {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}
}

func TestWatchVolumeBackendSelection(t *testing.T) {
	if w := watchVolume(argsVolume{Backend: backendPipewire}); w != nil {
		t.Error("pipewire backend should poll wpctl, got a watcher")
	}
	if w := watchVolume(argsVolume{Backend: backendPulseAudio}); w == nil {
		t.Error("pulseaudio backend should return a watcher")
	}
	// Auto with no reachable server falls back to polling.
	t.Setenv("PULSE_SERVER", "unix:/nonexistent/pulse/native")
	if w := watchVolume(argsVolume{Backend: backendVolumeAuto}); w != nil {
		t.Error("auto without a pulse server should fall back to polling")
	}
}

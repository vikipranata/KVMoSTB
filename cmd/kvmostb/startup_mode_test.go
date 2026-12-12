package main

/*
startupMode fallback tests (audit u12): the default resolution must be
revalidated against the device menu, and an invalid default falls back to the
first menu entry instead of a mode the dongle never offered.
*/

import (
	"testing"

	"kvmostb/internal/capture"
)

func TestStartupModeFallsBackToMenuWhenDefaultInvalid(t *testing.T) {
	t.Setenv("STREAM_RESOLUTION", "1920x1080")
	t.Setenv("STREAM_FPS", "30")
	menu := []capture.SizeInfo{{Width: 1920, Height: 1080, FPS: []int{25}}}
	got := startupMode(menu)
	if got.Width != 1920 || got.Height != 1080 || got.FPS != 25 {
		t.Fatalf("startupMode = %+v, want the 1080p25 menu entry", got)
	}
}

func TestStartupModeKeepsDefaultWhenOffered(t *testing.T) {
	t.Setenv("STREAM_RESOLUTION", "bogus")
	t.Setenv("STREAM_FPS", "")
	menu := []capture.SizeInfo{{Width: 1280, Height: 720, FPS: []int{30}}}
	got := startupMode(menu)
	if got.Width != 1280 || got.Height != 720 || got.FPS != 30 {
		t.Fatalf("startupMode = %+v, want the offered default", got)
	}
}

func TestStartupModeEmptyMenuKeepsDefault(t *testing.T) {
	t.Setenv("STREAM_RESOLUTION", "bogus")
	menu := []capture.SizeInfo{}
	got := startupMode(menu)
	if got.Width != capture.DefaultResolution.Width || got.FPS != capture.DefaultResolution.FPS {
		t.Fatalf("startupMode = %+v, want the default on an empty menu", got)
	}
}

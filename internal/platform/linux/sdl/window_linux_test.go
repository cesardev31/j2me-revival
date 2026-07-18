//go:build linux && cgo

package sdl

import (
	"os"
	"testing"
)

func TestSelectVideoDriverUsesXWaylandWhenAvailable(t *testing.T) {
	t.Setenv("SDL_VIDEODRIVER", "")
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("DISPLAY", ":0")
	selectVideoDriver()
	if got := os.Getenv("SDL_VIDEODRIVER"); got != "x11" {
		t.Fatalf("SDL_VIDEODRIVER = %q, want x11", got)
	}
}

func TestSelectVideoDriverPreservesExplicitChoice(t *testing.T) {
	t.Setenv("SDL_VIDEODRIVER", "wayland")
	t.Setenv("XDG_SESSION_TYPE", "wayland")
	t.Setenv("DISPLAY", ":0")
	selectVideoDriver()
	if got := os.Getenv("SDL_VIDEODRIVER"); got != "wayland" {
		t.Fatalf("SDL_VIDEODRIVER = %q, want explicit wayland", got)
	}
}

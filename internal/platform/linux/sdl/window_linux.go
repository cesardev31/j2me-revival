//go:build linux && cgo

// Package sdl adapts RGBA engine frames to a Linux SDL2 window.
package sdl

/*
#cgo pkg-config: sdl2
#include <SDL2/SDL.h>
#include <stdlib.h>

static Uint32 j2me_event_type(SDL_Event *event) { return event->type; }
static SDL_Keycode j2me_event_key(SDL_Event *event) { return event->key.keysym.sym; }
static Uint8 j2me_event_repeat(SDL_Event *event) { return event->key.repeat; }
static Uint32 j2me_rgba_format(void) { return SDL_PIXELFORMAT_RGBA32; }
static void j2me_set_nearest(void) { SDL_SetHint(SDL_HINT_RENDER_SCALE_QUALITY, "0"); }
*/
import "C"

import (
	"fmt"
	"os"
	"unsafe"

	"github.com/j2me-revival/j2me-revival/api"
)

// Window owns the platform resources needed to present engine frames.
type Window struct {
	window   *C.SDL_Window
	renderer *C.SDL_Renderer
	texture  *C.SDL_Texture
	width    int
	height   int
}

// New creates a scaled window. SDL calls must remain on the same OS thread.
func New(title string, width, height, scale int) (*Window, error) {
	if width <= 0 || height <= 0 || scale <= 0 {
		return nil, fmt.Errorf("positive window dimensions and scale are required")
	}
	selectVideoDriver()
	if C.SDL_InitSubSystem(C.SDL_INIT_VIDEO) != 0 {
		return nil, sdlError("initialize SDL")
	}
	C.j2me_set_nearest()
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	window := C.SDL_CreateWindow(cTitle, C.SDL_WINDOWPOS_CENTERED, C.SDL_WINDOWPOS_CENTERED, C.int(width*scale), C.int(height*scale), C.SDL_WINDOW_SHOWN|C.SDL_WINDOW_RESIZABLE)
	if window == nil {
		C.SDL_QuitSubSystem(C.SDL_INIT_VIDEO)
		return nil, sdlError("create window")
	}
	renderer := C.SDL_CreateRenderer(window, -1, C.SDL_RENDERER_ACCELERATED|C.SDL_RENDERER_PRESENTVSYNC)
	if renderer == nil {
		renderer = C.SDL_CreateRenderer(window, -1, C.SDL_RENDERER_SOFTWARE)
	}
	if renderer == nil {
		C.SDL_DestroyWindow(window)
		C.SDL_QuitSubSystem(C.SDL_INIT_VIDEO)
		return nil, sdlError("create renderer")
	}
	C.SDL_RenderSetLogicalSize(renderer, C.int(width), C.int(height))
	return &Window{window: window, renderer: renderer}, nil
}

// selectVideoDriver avoids libdecor plugin failures seen in some GNOME Wayland
// installations by using the available XWayland display. Explicit SDL choices
// always win, so users can still request the native Wayland backend.
func selectVideoDriver() {
	if os.Getenv("SDL_VIDEODRIVER") != "" {
		return
	}
	if os.Getenv("XDG_SESSION_TYPE") == "wayland" && os.Getenv("DISPLAY") != "" {
		_ = os.Setenv("SDL_VIDEODRIVER", "x11")
	}
}

// Present uploads one immutable RGBA8888 frame and displays it.
func (w *Window) Present(frame api.Frame) error {
	if err := validateFrame(frame); err != nil {
		return err
	}
	if w.texture == nil || w.width != frame.Width || w.height != frame.Height {
		if w.texture != nil {
			C.SDL_DestroyTexture(w.texture)
		}
		w.texture = C.SDL_CreateTexture(w.renderer, C.j2me_rgba_format(), C.SDL_TEXTUREACCESS_STREAMING, C.int(frame.Width), C.int(frame.Height))
		if w.texture == nil {
			return sdlError("create texture")
		}
		w.width, w.height = frame.Width, frame.Height
		C.SDL_RenderSetLogicalSize(w.renderer, C.int(frame.Width), C.int(frame.Height))
	}
	if C.SDL_UpdateTexture(w.texture, nil, unsafe.Pointer(&frame.Pixels[0]), C.int(frame.Stride)) != 0 {
		return sdlError("upload frame")
	}
	if C.SDL_RenderClear(w.renderer) != 0 || C.SDL_RenderCopy(w.renderer, w.texture, nil, nil) != 0 {
		return sdlError("render frame")
	}
	C.SDL_RenderPresent(w.renderer)
	return nil
}

// Poll returns false after the user closes the window. Input is intentionally
// ignored until the Java ME virtual-key adapter is introduced.
func (w *Window) Poll() bool {
	open, _ := w.PollInput()
	return open
}

// KeyTransition is a platform event translated to the public virtual keypad.
type KeyTransition struct {
	Key     api.VirtualKey
	Pressed bool
}

func (w *Window) PollInput() (bool, []KeyTransition) {
	var event C.SDL_Event
	transitions := make([]KeyTransition, 0)
	for C.SDL_PollEvent(&event) != 0 {
		eventType := C.j2me_event_type(&event)
		if eventType == C.SDL_QUIT {
			return false, transitions
		}
		if (eventType == C.SDL_KEYDOWN || eventType == C.SDL_KEYUP) && C.j2me_event_repeat(&event) == 0 {
			if key, found := virtualKey(C.j2me_event_key(&event)); found {
				transitions = append(transitions, KeyTransition{Key: key, Pressed: eventType == C.SDL_KEYDOWN})
			}
		}
	}
	return true, transitions
}

func virtualKey(key C.SDL_Keycode) (api.VirtualKey, bool) {
	switch key {
	case C.SDLK_UP:
		return api.KeyUp, true
	case C.SDLK_DOWN:
		return api.KeyDown, true
	case C.SDLK_LEFT:
		return api.KeyLeft, true
	case C.SDLK_RIGHT:
		return api.KeyRight, true
	case C.SDLK_RETURN, C.SDLK_SPACE:
		return api.KeyFire, true
	case C.SDLK_F1, C.SDLK_q:
		return api.KeySoft1, true
	case C.SDLK_F2, C.SDLK_e:
		return api.KeySoft2, true
	case C.SDLK_BACKSPACE, C.SDLK_ESCAPE:
		return api.KeyClear, true
	case C.SDLK_ASTERISK:
		return api.KeyStar, true
	case C.SDLK_HASH:
		return api.KeyPound, true
	case C.SDLK_0, C.SDLK_KP_0:
		return api.Key0, true
	case C.SDLK_1, C.SDLK_KP_1:
		return api.Key1, true
	case C.SDLK_2, C.SDLK_KP_2:
		return api.Key2, true
	case C.SDLK_3, C.SDLK_KP_3:
		return api.Key3, true
	case C.SDLK_4, C.SDLK_KP_4:
		return api.Key4, true
	case C.SDLK_5, C.SDLK_KP_5:
		return api.Key5, true
	case C.SDLK_6, C.SDLK_KP_6:
		return api.Key6, true
	case C.SDLK_7, C.SDLK_KP_7:
		return api.Key7, true
	case C.SDLK_8, C.SDLK_KP_8:
		return api.Key8, true
	case C.SDLK_9, C.SDLK_KP_9:
		return api.Key9, true
	default:
		return api.KeyUnknown, false
	}
}

// Close releases all SDL resources.
func (w *Window) Close() {
	if w.texture != nil {
		C.SDL_DestroyTexture(w.texture)
		w.texture = nil
	}
	if w.renderer != nil {
		C.SDL_DestroyRenderer(w.renderer)
		w.renderer = nil
	}
	if w.window != nil {
		C.SDL_DestroyWindow(w.window)
		w.window = nil
	}
	C.SDL_QuitSubSystem(C.SDL_INIT_VIDEO)
}

func validateFrame(frame api.Frame) error {
	if frame.Format != api.PixelFormatRGBA8888 {
		return fmt.Errorf("unsupported pixel format %d", frame.Format)
	}
	if frame.Width <= 0 || frame.Height <= 0 || frame.Stride < frame.Width*4 || len(frame.Pixels) < frame.Stride*frame.Height {
		return fmt.Errorf("invalid RGBA frame dimensions")
	}
	return nil
}

func sdlError(operation string) error {
	return fmt.Errorf("%s: %s", operation, C.GoString(C.SDL_GetError()))
}

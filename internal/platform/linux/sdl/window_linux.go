//go:build linux && cgo

// Package sdl adapts RGBA engine frames to a Linux SDL2 window.
package sdl

/*
#cgo pkg-config: sdl2
#include <SDL2/SDL.h>
#include <stdlib.h>

static Uint32 j2me_event_type(SDL_Event *event) { return event->type; }
static Uint32 j2me_rgba_format(void) { return SDL_PIXELFORMAT_RGBA32; }
static void j2me_set_nearest(void) { SDL_SetHint(SDL_HINT_RENDER_SCALE_QUALITY, "0"); }
*/
import "C"

import (
	"fmt"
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
	if C.SDL_Init(C.SDL_INIT_VIDEO) != 0 {
		return nil, sdlError("initialize SDL")
	}
	C.j2me_set_nearest()
	cTitle := C.CString(title)
	defer C.free(unsafe.Pointer(cTitle))
	window := C.SDL_CreateWindow(cTitle, C.SDL_WINDOWPOS_CENTERED, C.SDL_WINDOWPOS_CENTERED, C.int(width*scale), C.int(height*scale), C.SDL_WINDOW_SHOWN|C.SDL_WINDOW_RESIZABLE)
	if window == nil {
		C.SDL_Quit()
		return nil, sdlError("create window")
	}
	renderer := C.SDL_CreateRenderer(window, -1, C.SDL_RENDERER_ACCELERATED|C.SDL_RENDERER_PRESENTVSYNC)
	if renderer == nil {
		renderer = C.SDL_CreateRenderer(window, -1, C.SDL_RENDERER_SOFTWARE)
	}
	if renderer == nil {
		C.SDL_DestroyWindow(window)
		C.SDL_Quit()
		return nil, sdlError("create renderer")
	}
	C.SDL_RenderSetLogicalSize(renderer, C.int(width), C.int(height))
	return &Window{window: window, renderer: renderer}, nil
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
	var event C.SDL_Event
	for C.SDL_PollEvent(&event) != 0 {
		if C.j2me_event_type(&event) == C.SDL_QUIT {
			return false
		}
	}
	return true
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
	C.SDL_Quit()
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

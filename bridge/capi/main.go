// Package main exports the stable C boundary consumed by replaceable UIs.
package main

/*
#include <stdint.h>
#include <stdlib.h>
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"

	"github.com/j2me-revival/j2me-revival/api"
	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
	enginecore "github.com/j2me-revival/j2me-revival/internal/engine"
	linuxsdl "github.com/j2me-revival/j2me-revival/internal/platform/linux/sdl"
)

type instance struct {
	mu        sync.Mutex
	runtime   *enginecore.Runtime
	audio     *linuxsdl.AudioSink
	lastError string
}

var registry = struct {
	sync.RWMutex
	items map[uint64]*instance
}{items: make(map[uint64]*instance)}

var nextHandle atomic.Uint64

func main() {}

//export j2me_create
func j2me_create() C.uint64_t {
	audio, err := linuxsdl.NewAudioSink()
	var sink engineaudio.Sink = engineaudio.DiscardSink{}
	lastError := ""
	if err == nil {
		sink = audio
	} else {
		lastError = "audio desactivado: " + err.Error()
	}
	handle := nextHandle.Add(1)
	registry.Lock()
	registry.items[handle] = &instance{runtime: enginecore.New(sink), audio: audio, lastError: lastError}
	registry.Unlock()
	return C.uint64_t(handle)
}

//export j2me_destroy
func j2me_destroy(raw C.uint64_t) {
	handle := uint64(raw)
	registry.Lock()
	item := registry.items[handle]
	delete(registry.items, handle)
	registry.Unlock()
	if item == nil {
		return
	}
	item.mu.Lock()
	_ = item.runtime.Shutdown(context.Background())
	if item.audio != nil {
		item.audio.Close()
	}
	item.mu.Unlock()
}

//export j2me_load_path
func j2me_load_path(raw C.uint64_t, path *C.char) C.int {
	if path == nil {
		return C.int(-1)
	}
	return withInstance(raw, func(item *instance) error {
		_, err := item.runtime.LoadPath(context.Background(), C.GoString(path))
		return err
	})
}

//export j2me_start
func j2me_start(raw C.uint64_t) C.int {
	return withInstance(raw, func(item *instance) error { return item.runtime.Start(context.Background()) })
}

//export j2me_pause
func j2me_pause(raw C.uint64_t) C.int {
	return withInstance(raw, func(item *instance) error { return item.runtime.Pause(context.Background()) })
}

//export j2me_resume
func j2me_resume(raw C.uint64_t) C.int {
	return withInstance(raw, func(item *instance) error { return item.runtime.Resume(context.Background()) })
}

//export j2me_stop
func j2me_stop(raw C.uint64_t) C.int {
	return withInstance(raw, func(item *instance) error { return item.runtime.Stop(context.Background()) })
}

//export j2me_reset
func j2me_reset(raw C.uint64_t) C.int {
	return withInstance(raw, func(item *instance) error { return item.runtime.Reset(context.Background()) })
}

//export j2me_key
func j2me_key(raw C.uint64_t, key C.int, pressed C.int) C.int {
	return withInstance(raw, func(item *instance) error {
		if pressed != 0 {
			return item.runtime.PressKey(context.Background(), api.VirtualKey(key))
		}
		return item.runtime.ReleaseKey(context.Background(), api.VirtualKey(key))
	})
}

//export j2me_pointer
func j2me_pointer(raw C.uint64_t, x, y, action C.int) C.int {
	return withInstance(raw, func(item *instance) error {
		switch int(action) {
		case 0:
			return item.runtime.PointerPressed(context.Background(), int32(x), int32(y))
		case 1:
			return item.runtime.PointerDragged(context.Background(), int32(x), int32(y))
		case 2:
			return item.runtime.PointerReleased(context.Background(), int32(x), int32(y))
		default:
			return fmt.Errorf("unsupported pointer action %d", action)
		}
	})
}

//export j2me_state
func j2me_state(raw C.uint64_t) C.int {
	item := lookup(uint64(raw))
	if item == nil {
		return C.int(-1)
	}
	return C.int(item.runtime.State())
}

//export j2me_copy_frame
func j2me_copy_frame(raw C.uint64_t, destination *C.uint8_t, capacity C.int, width, height, stride *C.int, sequence *C.uint64_t) C.int {
	item := lookup(uint64(raw))
	if item == nil {
		return C.int(-1)
	}
	item.mu.Lock()
	defer item.mu.Unlock()
	frame, err := item.runtime.GetFrame(context.Background())
	if err != nil {
		item.lastError = err.Error()
		return C.int(-1)
	}
	if width != nil {
		*width = C.int(frame.Width)
	}
	if height != nil {
		*height = C.int(frame.Height)
	}
	if stride != nil {
		*stride = C.int(frame.Stride)
	}
	if sequence != nil {
		*sequence = C.uint64_t(frame.Sequence)
	}
	required := len(frame.Pixels)
	if destination == nil || int(capacity) < required {
		return C.int(required)
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(destination)), required), frame.Pixels)
	return C.int(required)
}

//export j2me_game_name
func j2me_game_name(raw C.uint64_t, destination *C.char, capacity C.int) C.int {
	item := lookup(uint64(raw))
	if item == nil {
		return copyString("", destination, capacity)
	}
	return copyString(item.runtime.Metadata().Name, destination, capacity)
}

//export j2me_last_error
func j2me_last_error(raw C.uint64_t, destination *C.char, capacity C.int) C.int {
	item := lookup(uint64(raw))
	if item == nil {
		return copyString("invalid engine handle", destination, capacity)
	}
	item.mu.Lock()
	message := item.lastError
	if err := item.runtime.LastError(); err != nil {
		message = err.Error()
	}
	item.mu.Unlock()
	return copyString(message, destination, capacity)
}

//export j2me_alloc
func j2me_alloc(size C.int) unsafe.Pointer {
	if size <= 0 {
		return nil
	}
	return C.malloc(C.size_t(size))
}

//export j2me_free
func j2me_free(pointer unsafe.Pointer) { C.free(pointer) }

func withInstance(raw C.uint64_t, operation func(*instance) error) C.int {
	item := lookup(uint64(raw))
	if item == nil {
		return C.int(-1)
	}
	item.mu.Lock()
	defer item.mu.Unlock()
	if err := operation(item); err != nil {
		item.lastError = err.Error()
		return C.int(-1)
	}
	item.lastError = ""
	return 0
}

func lookup(handle uint64) *instance {
	registry.RLock()
	defer registry.RUnlock()
	return registry.items[handle]
}

func copyString(value string, destination *C.char, capacity C.int) C.int {
	required := len(value) + 1
	if destination == nil || capacity <= 0 {
		return C.int(required)
	}
	buffer := unsafe.Slice((*byte)(unsafe.Pointer(destination)), int(capacity))
	limit := min(len(value), len(buffer)-1)
	copy(buffer[:limit], value)
	buffer[limit] = 0
	return C.int(required)
}

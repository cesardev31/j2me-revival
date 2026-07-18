// Command j2me-ffi exposes the platform-neutral engine boundary for Flutter.
// Build on Linux with: go build -buildmode=c-shared -o libj2me_ffi.so ./bridge/ffi
package main

/*
#include <stdint.h>
*/
import "C"

import (
	"context"
	"fmt"
	"sync"
	"unsafe"

	"github.com/j2me-revival/j2me-revival/api"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bootstrap"
)

type runtime struct {
	mu      sync.Mutex
	session *bootstrap.Session
	cancel  context.CancelFunc
	done    chan struct{}
	state   api.LifecycleState
	err     string
}

var runtimes = struct {
	sync.Mutex
	next  uint64
	items map[uint64]*runtime
}{items: make(map[uint64]*runtime)}

func main() {}

//export J2ME_Open
func J2ME_Open(path *C.char) C.uint64_t {
	if path == nil {
		return 0
	}
	session, err := bootstrap.OpenSession(context.Background(), C.GoString(path), 100_000)
	if err != nil {
		return 0
	}
	runtimes.Lock()
	runtimes.next++
	id := runtimes.next
	runtimes.items[id] = &runtime{session: session, state: api.StateLoaded}
	runtimes.Unlock()
	return C.uint64_t(id)
}

//export J2ME_Start
func J2ME_Start(id C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	r.mu.Lock()
	if r.state == api.StateRunning {
		r.mu.Unlock()
		return 0
	}
	ctx, cancel := context.WithCancel(context.Background())
	r.cancel = cancel
	r.done = make(chan struct{})
	done := r.done
	r.state = api.StateRunning
	r.mu.Unlock()
	go func() {
		defer close(done)
		err := r.session.Run(ctx, 10_000)
		if err != nil && err != context.Canceled {
			r.mu.Lock()
			r.err = err.Error()
			r.state = api.StateStopped
			r.mu.Unlock()
		}
	}()
	return 0
}

//export J2ME_Pause
func J2ME_Pause(id C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.state = api.StatePaused
	done := r.done
	r.mu.Unlock()
	if done != nil {
		<-done
	}
	return 0
}

//export J2ME_Resume
func J2ME_Resume(id C.uint64_t) C.int { return J2ME_Start(id) }

//export J2ME_Frame
func J2ME_Frame(id C.uint64_t, destination *C.uint8_t, capacity C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok || destination == nil {
		return -1
	}
	frame, err := r.session.Snapshot()
	if err != nil || uint64(len(frame.Pixels)) > uint64(capacity) {
		return -1
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(destination)), int(capacity)), frame.Pixels)
	return C.int(frame.Sequence)
}

//export J2ME_Key
func J2ME_Key(id C.uint64_t, key C.int, pressed C.int) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	virtualKey := api.VirtualKey(key)
	var err error
	if pressed != 0 {
		err = r.session.PressKey(virtualKey)
	} else {
		err = r.session.ReleaseKey(virtualKey)
	}
	if err != nil {
		setError(r, err)
		return -1
	}
	return 0
}

//export J2ME_LastError
func J2ME_LastError(id C.uint64_t, destination *C.char, capacity C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok || destination == nil || capacity == 0 {
		return -1
	}
	r.mu.Lock()
	message := r.err
	r.mu.Unlock()
	contents := []byte(message)
	if uint64(len(contents))+1 > uint64(capacity) {
		contents = contents[:int(capacity)-1]
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(destination)), int(capacity)), contents)
	unsafe.Slice((*byte)(unsafe.Pointer(destination)), int(capacity))[len(contents)] = 0
	return C.int(len(contents))
}

//export J2ME_Close
func J2ME_Close(id C.uint64_t) C.int {
	runtimes.Lock()
	r := runtimes.items[uint64(id)]
	delete(runtimes.items, uint64(id))
	runtimes.Unlock()
	if r == nil {
		return -1
	}
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.state = api.StateShutdown
	done := r.done
	r.mu.Unlock()
	if done != nil {
		<-done
	}
	if err := r.session.Close(); err != nil {
		setError(r, err)
		return -1
	}
	return 0
}

func getRuntime(id uint64) (*runtime, bool) {
	runtimes.Lock()
	r, ok := runtimes.items[id]
	runtimes.Unlock()
	return r, ok
}
func setError(r *runtime, err error) { r.mu.Lock(); r.err = fmt.Sprint(err); r.mu.Unlock() }

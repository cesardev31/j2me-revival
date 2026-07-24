// Command j2me-ffi exposes the platform-neutral engine boundary for Flutter.
// Build on Linux with: go build -buildmode=c-shared -o libj2me_ffi.so ./bridge/ffi
package main

/*
#include <stdint.h>
*/
import "C"

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"sync"
	"unsafe"

	"github.com/j2me-revival/j2me-revival/api"
	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bootstrap"
	linuxsdl "github.com/j2me-revival/j2me-revival/internal/platform/linux/sdl"
)

type runtime struct {
	mu      sync.Mutex
	session *bootstrap.Session
	audio   *linuxsdl.AudioSink
	cancel  context.CancelFunc
	done    chan struct{}
	state   api.LifecycleState
	frame   api.Frame
	err     string
	cleanup sync.Once
}

var runtimes = struct {
	sync.Mutex
	next  uint64
	items map[uint64]*runtime
}{items: make(map[uint64]*runtime)}

func main() {}

type gameMetadata struct {
	Name     string `json:"name"`
	Vendor   string `json:"vendor"`
	Version  string `json:"version"`
	IconPath string `json:"iconPath"`
}

//export J2ME_Inspect
func J2ME_Inspect(path *C.char, destination *C.char, capacity C.uint64_t) C.int {
	metadata, file, err := inspectArchive(path)
	if err != nil {
		return -1
	}
	defer file.Close()
	contents, err := json.Marshal(gameMetadata{
		Name: metadata.Name, Vendor: metadata.Vendor,
		Version: metadata.Version, IconPath: metadata.IconPath,
	})
	if err != nil {
		return -1
	}
	return copyBytes(contents, unsafe.Pointer(destination), uint64(capacity), true)
}

//export J2ME_Icon
func J2ME_Icon(path *C.char, destination *C.uint8_t, capacity C.uint64_t) C.int {
	metadata, file, err := inspectArchive(path)
	if err != nil || metadata.IconPath == "" {
		return -1
	}
	defer file.Close()
	icon, err := jararchive.NewInspector().OpenIcon(
		context.Background(), file, fileSize(file), metadata.IconPath,
	)
	if err != nil {
		return -1
	}
	defer icon.Close()
	contents, err := io.ReadAll(icon)
	if err != nil {
		return -1
	}
	return copyBytes(contents, unsafe.Pointer(destination), uint64(capacity), false)
}

func inspectArchive(path *C.char) (api.GameMetadata, *os.File, error) {
	if path == nil {
		return api.GameMetadata{}, nil, fmt.Errorf("path is required")
	}
	file, err := os.Open(C.GoString(path))
	if err != nil {
		return api.GameMetadata{}, nil, err
	}
	metadata, err := jararchive.NewInspector().Inspect(
		context.Background(), file, fileSize(file),
	)
	if err != nil {
		file.Close()
		return api.GameMetadata{}, nil, err
	}
	return metadata, file, nil
}

func fileSize(file *os.File) int64 {
	info, err := file.Stat()
	if err != nil {
		return 0
	}
	return info.Size()
}

func copyBytes(contents []byte, destination unsafe.Pointer, capacity uint64, terminate bool) C.int {
	required := len(contents)
	if terminate {
		required++
	}
	if destination == nil || capacity == 0 {
		return C.int(len(contents))
	}
	if uint64(required) > capacity {
		return -2
	}
	target := unsafe.Slice((*byte)(destination), int(capacity))
	copy(target, contents)
	if terminate {
		target[len(contents)] = 0
	}
	return C.int(len(contents))
}

//export J2ME_Open
func J2ME_Open(path *C.char) C.uint64_t {
	return openRuntime(path, 240, 320)
}

//export J2ME_OpenSized
func J2ME_OpenSized(path *C.char, width, height C.int) C.uint64_t {
	return openRuntime(path, int(width), int(height))
}

func openRuntime(path *C.char, width, height int) C.uint64_t {
	if path == nil {
		return 0
	}
	if width <= 0 || height <= 0 || width > 2048 || height > 2048 {
		return 0
	}
	audio, audioErr := linuxsdl.NewAudioSink()
	var sink engineaudio.Sink = engineaudio.DiscardSink{}
	if audioErr == nil {
		sink = audio
	}
	session, err := bootstrap.OpenSessionWithDisplay(context.Background(), C.GoString(path), 100_000, width, height, sink)
	if err != nil {
		if audio != nil {
			audio.Close()
		}
		return 0
	}
	runtimes.Lock()
	runtimes.next++
	id := runtimes.next
	r := &runtime{session: session, audio: audio, state: api.StateLoaded}
	if audioErr != nil {
		r.err = "audio desactivado: " + audioErr.Error()
	}
	runtimes.items[id] = r
	runtimes.Unlock()
	return C.uint64_t(id)
}

//export J2ME_FrameInfo
func J2ME_FrameInfo(id C.uint64_t, width, height, stride *C.int, sequence *C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	frame, err := currentFrame(r)
	if err != nil {
		setError(r, err)
		return -1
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
	return C.int(len(frame.Pixels))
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
	frame, err := currentFrame(r)
	if err != nil || uint64(len(frame.Pixels)) > uint64(capacity) {
		return -1
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(destination)), int(capacity)), frame.Pixels)
	return C.int(frame.Sequence)
}

//export J2ME_FrameLatest
func J2ME_FrameLatest(id, afterSequence C.uint64_t, hasSequence C.int, destination *C.uint8_t, capacity C.uint64_t, width, height, stride *C.int, sequence *C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok || destination == nil {
		return -1
	}
	frame, err := currentFrame(r)
	if err != nil {
		setError(r, err)
		return -1
	}
	if hasSequence != 0 && frame.Sequence <= uint64(afterSequence) {
		return 0
	}
	if uint64(len(frame.Pixels)) > uint64(capacity) {
		return -2
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(destination)), len(frame.Pixels)), frame.Pixels)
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
	return C.int(len(frame.Pixels))
}

func currentFrame(r *runtime) (api.Frame, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	// The session channel already contains at most the newest completed frame.
	// Consume one item only: trying to drain until empty can starve forever when
	// a fast game publishes concurrently with the UI poll.
	select {
	case frame := <-r.session.Frames():
		r.frame = frame
		return frame, nil
	default:
	}
	if len(r.frame.Pixels) != 0 {
		return r.frame, nil
	}
	frame, err := r.session.Snapshot()
	if err != nil {
		return api.Frame{}, err
	}
	r.frame = frame
	return frame, nil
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

//export J2ME_Pointer
func J2ME_Pointer(id C.uint64_t, x, y, action C.int) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	var err error
	switch int(action) {
	case 0:
		err = r.session.PointerPressed(int32(x), int32(y))
	case 1:
		err = r.session.PointerDragged(int32(x), int32(y))
	case 2:
		err = r.session.PointerReleased(int32(x), int32(y))
	default:
		err = fmt.Errorf("unsupported pointer action %d", action)
	}
	if err != nil {
		setError(r, err)
		return -1
	}
	return 0
}

//export J2ME_AudioAvailable
func J2ME_AudioAvailable(id C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	if r.audio == nil {
		return 0
	}
	return 1
}

//export J2ME_State
func J2ME_State(id C.uint64_t) C.int {
	r, ok := getRuntime(uint64(id))
	if !ok {
		return -1
	}
	r.mu.Lock()
	state := r.state
	r.mu.Unlock()
	return C.int(state)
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
		select {
		case <-done:
		default:
			go func() {
				<-done
				_ = cleanupRuntime(r)
			}()
			return 0
		}
	}
	if err := cleanupRuntime(r); err != nil {
		setError(r, err)
		return -1
	}
	return 0
}

func cleanupRuntime(r *runtime) error {
	var closeErr error
	r.cleanup.Do(func() {
		closeErr = r.session.Close()
		if r.audio != nil {
			r.audio.Close()
		}
	})
	return closeErr
}

func getRuntime(id uint64) (*runtime, bool) {
	runtimes.Lock()
	r, ok := runtimes.items[id]
	runtimes.Unlock()
	return r, ok
}
func setError(r *runtime, err error) { r.mu.Lock(); r.err = fmt.Sprint(err); r.mu.Unlock() }

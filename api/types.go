package api

import "time"

// LifecycleState describes the externally observable state of an Engine.
type LifecycleState uint8

const (
	StateIdle LifecycleState = iota
	StateLoaded
	StateRunning
	StatePaused
	StateStopped
	StateShutdown
)

// PixelFormat identifies the byte layout used by a Frame.
type PixelFormat uint8

const (
	PixelFormatRGBA8888 PixelFormat = iota + 1
)

// Frame is an immutable snapshot from the graphics pipeline. Pixels are owned
// by the caller after GetFrame returns.
type Frame struct {
	Width    int
	Height   int
	Stride   int
	Format   PixelFormat
	Sequence uint64
	Pixels   []byte
}

// AudioFormat describes interleaved PCM samples.
type AudioFormat struct {
	SampleRate int
	Channels   int
	BitDepth   int
}

// AudioBuffer is an immutable audio snapshot owned by its caller.
type AudioBuffer struct {
	Format   AudioFormat
	Sequence uint64
	Samples  []byte
}

// VirtualKey is a device-independent Java ME keypad key.
type VirtualKey int16

const (
	KeyUnknown VirtualKey = 0
	Key0       VirtualKey = 1
	Key1       VirtualKey = 2
	Key2       VirtualKey = 3
	Key3       VirtualKey = 4
	Key4       VirtualKey = 5
	Key5       VirtualKey = 6
	Key6       VirtualKey = 7
	Key7       VirtualKey = 8
	Key8       VirtualKey = 9
	Key9       VirtualKey = 10
	KeyStar    VirtualKey = 11
	KeyPound   VirtualKey = 12
	KeyUp      VirtualKey = 13
	KeyDown    VirtualKey = 14
	KeyLeft    VirtualKey = 15
	KeyRight   VirtualKey = 16
	KeyFire    VirtualKey = 17
	KeySoft1   VirtualKey = 18
	KeySoft2   VirtualKey = 19
	KeyClear   VirtualKey = 20
)

// GameMetadata contains normalized information discovered in a user package.
type GameMetadata struct {
	Name         string
	Vendor       string
	Version      string
	MIDletClass  string
	IconPath     string
	RequiredCLDC string
	RequiredMIDP string
	ImportedAt   time.Time
}

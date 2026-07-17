package api

import (
	"context"
	"io"
)

// Engine is the lifecycle and I/O boundary exposed by the emulator core.
// Implementations must document whether individual methods are safe for
// concurrent use.
type Engine interface {
	LoadJAR(context.Context, PackageSource) (GameMetadata, error)
	Start(context.Context) error
	Pause(context.Context) error
	Resume(context.Context) error
	Stop(context.Context) error
	Reset(context.Context) error
	Shutdown(context.Context) error

	PressKey(context.Context, VirtualKey) error
	ReleaseKey(context.Context, VirtualKey) error
	GetFrame(context.Context) (Frame, error)
	GetAudioBuffer(context.Context) (AudioBuffer, error)

	SaveState(context.Context, io.Writer) error
	LoadState(context.Context, io.Reader) error
	State() LifecycleState
}

// PackageSource contains user-supplied game data. JAD is optional. ReaderAt is
// used so archive implementations can inspect a JAR without owning its storage.
type PackageSource struct {
	Name    string
	JAR     io.ReaderAt
	JARSize int64
	JAD     io.Reader
}

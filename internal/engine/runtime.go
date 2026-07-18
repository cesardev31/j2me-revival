// Package engine coordinates one emulator session behind the public API.
package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"time"

	"github.com/j2me-revival/j2me-revival/api"
	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bootstrap"
)

const lifecycleBudget = 100_000

// Runtime is a concurrency-safe implementation of api.Engine.
type Runtime struct {
	mu        sync.RWMutex
	state     api.LifecycleState
	path      string
	temporary bool
	metadata  api.GameMetadata
	session   *bootstrap.Session
	sink      engineaudio.Sink
	runCancel context.CancelFunc
	runDone   chan struct{}
	lastError error
}

func New(sink engineaudio.Sink) *Runtime {
	if sink == nil {
		sink = engineaudio.DiscardSink{}
	}
	return &Runtime{state: api.StateIdle, sink: sink}
}

// LoadPath avoids copying a package already represented by a local file.
func (r *Runtime) LoadPath(ctx context.Context, path string) (api.GameMetadata, error) {
	if path == "" {
		return api.GameMetadata{}, api.NewError(api.ErrorInvalidArgument, "load jar", fmt.Errorf("path is required"))
	}
	file, err := os.Open(path)
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorIO, "load jar", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorIO, "load jar", err)
	}
	metadata, err := jararchive.NewInspector().Inspect(ctx, file, info.Size())
	if err != nil {
		return api.GameMetadata{}, err
	}
	metadata.ImportedAt = time.Now()
	if err := r.replaceSource(path, false, metadata); err != nil {
		return api.GameMetadata{}, err
	}
	return metadata, nil
}

func (r *Runtime) LoadJAR(ctx context.Context, source api.PackageSource) (api.GameMetadata, error) {
	if source.JAR == nil || source.JARSize <= 0 {
		return api.GameMetadata{}, api.NewError(api.ErrorInvalidArgument, "load jar", fmt.Errorf("JAR source and size are required"))
	}
	metadata, err := jararchive.NewInspector().Inspect(ctx, source.JAR, source.JARSize)
	if err != nil {
		return api.GameMetadata{}, err
	}
	temporary, err := os.CreateTemp("", "j2me-revival-*.jar")
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorIO, "stage jar", err)
	}
	temporaryPath := temporary.Name()
	cleanup := func() { _ = temporary.Close(); _ = os.Remove(temporaryPath) }
	section := io.NewSectionReader(source.JAR, 0, source.JARSize)
	if _, err := io.Copy(temporary, section); err != nil {
		cleanup()
		return api.GameMetadata{}, api.NewError(api.ErrorIO, "stage jar", err)
	}
	if err := temporary.Close(); err != nil {
		_ = os.Remove(temporaryPath)
		return api.GameMetadata{}, api.NewError(api.ErrorIO, "stage jar", err)
	}
	metadata.ImportedAt = time.Now()
	if err := r.replaceSource(temporaryPath, true, metadata); err != nil {
		_ = os.Remove(temporaryPath)
		return api.GameMetadata{}, err
	}
	return metadata, nil
}

func (r *Runtime) replaceSource(path string, temporary bool, metadata api.GameMetadata) error {
	if err := r.Stop(context.Background()); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state == api.StateShutdown {
		return api.NewError(api.ErrorInvalidState, "load jar", fmt.Errorf("engine is shut down"))
	}
	oldPath, oldTemporary := r.path, r.temporary
	r.path, r.temporary, r.metadata = path, temporary, metadata
	r.state = api.StateLoaded
	r.lastError = nil
	if oldTemporary && oldPath != path {
		_ = os.Remove(oldPath)
	}
	return nil
}

func (r *Runtime) Start(ctx context.Context) error {
	r.mu.Lock()
	if r.state != api.StateLoaded && r.state != api.StateStopped {
		state := r.state
		r.mu.Unlock()
		return invalidState("start", state)
	}
	path := r.path
	if r.session != nil {
		_ = r.session.Close()
		r.session = nil
	}
	r.mu.Unlock()

	session, err := bootstrap.OpenSession(ctx, path, lifecycleBudget, r.sink)
	if err != nil {
		r.recordFailure(err)
		return err
	}
	r.mu.Lock()
	r.session = session
	r.state = api.StateRunning
	r.lastError = nil
	r.startRunLocked()
	r.mu.Unlock()
	return nil
}

func (r *Runtime) startRunLocked() {
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.runCancel, r.runDone = cancel, done
	session := r.session
	go func() {
		err := session.Run(runCtx, 10_000)
		r.mu.Lock()
		if r.runDone == done {
			r.runCancel, r.runDone = nil, nil
			if err != nil && !errors.Is(err, context.Canceled) {
				r.lastError = err
				r.state = api.StateStopped
			}
		}
		r.mu.Unlock()
		close(done)
	}()
}

func (r *Runtime) Pause(context.Context) error {
	r.mu.Lock()
	if r.state != api.StateRunning {
		state := r.state
		r.mu.Unlock()
		return invalidState("pause", state)
	}
	cancel, done := r.runCancel, r.runDone
	r.state = api.StatePaused
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	return nil
}

func (r *Runtime) Resume(context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.state != api.StatePaused || r.session == nil {
		return invalidState("resume", r.state)
	}
	r.state = api.StateRunning
	r.startRunLocked()
	return nil
}

func (r *Runtime) Stop(context.Context) error {
	r.mu.Lock()
	if r.state == api.StateIdle || r.state == api.StateLoaded || r.state == api.StateShutdown {
		r.mu.Unlock()
		return nil
	}
	cancel, done, session := r.runCancel, r.runDone, r.session
	r.runCancel, r.runDone, r.session = nil, nil, nil
	r.state = api.StateStopped
	r.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
	if session != nil {
		return session.Close()
	}
	return nil
}

func (r *Runtime) Reset(ctx context.Context) error {
	if err := r.Stop(ctx); err != nil {
		return err
	}
	return r.Start(ctx)
}

func (r *Runtime) Shutdown(ctx context.Context) error {
	if err := r.Stop(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.temporary && r.path != "" {
		_ = os.Remove(r.path)
	}
	r.path, r.temporary = "", false
	r.state = api.StateShutdown
	return nil
}

func (r *Runtime) PressKey(ctx context.Context, key api.VirtualKey) error {
	return r.withSession(ctx, "press key", func(session *bootstrap.Session) error { return session.PressKey(key) })
}

func (r *Runtime) ReleaseKey(ctx context.Context, key api.VirtualKey) error {
	return r.withSession(ctx, "release key", func(session *bootstrap.Session) error { return session.ReleaseKey(key) })
}

func (r *Runtime) PointerPressed(ctx context.Context, x, y int32) error {
	return r.withSession(ctx, "press pointer", func(session *bootstrap.Session) error { return session.PointerPressed(x, y) })
}

func (r *Runtime) PointerDragged(ctx context.Context, x, y int32) error {
	return r.withSession(ctx, "drag pointer", func(session *bootstrap.Session) error { return session.PointerDragged(x, y) })
}

func (r *Runtime) PointerReleased(ctx context.Context, x, y int32) error {
	return r.withSession(ctx, "release pointer", func(session *bootstrap.Session) error { return session.PointerReleased(x, y) })
}

func (r *Runtime) withSession(ctx context.Context, operation string, action func(*bootstrap.Session) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.RLock()
	session, state := r.session, r.state
	r.mu.RUnlock()
	if session == nil || state != api.StateRunning {
		return invalidState(operation, state)
	}
	return action(session)
}

func (r *Runtime) GetFrame(ctx context.Context) (api.Frame, error) {
	if err := ctx.Err(); err != nil {
		return api.Frame{}, err
	}
	r.mu.RLock()
	session := r.session
	r.mu.RUnlock()
	if session == nil {
		return api.Frame{}, invalidState("get frame", r.State())
	}
	return session.Snapshot()
}

func (*Runtime) GetAudioBuffer(context.Context) (api.AudioBuffer, error) {
	return api.AudioBuffer{}, api.NewError(api.ErrorUnsupported, "get audio buffer", fmt.Errorf("audio is streamed to the configured sink"))
}

func (*Runtime) SaveState(context.Context, io.Writer) error {
	return api.NewError(api.ErrorUnsupported, "save state", fmt.Errorf("JVM snapshots are not implemented"))
}

func (*Runtime) LoadState(context.Context, io.Reader) error {
	return api.NewError(api.ErrorUnsupported, "load state", fmt.Errorf("JVM snapshots are not implemented"))
}

func (r *Runtime) State() api.LifecycleState {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.state
}

func (r *Runtime) Metadata() api.GameMetadata {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.metadata
}

func (r *Runtime) LastError() error {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.lastError
}

func (r *Runtime) recordFailure(err error) {
	r.mu.Lock()
	r.lastError = err
	r.state = api.StateStopped
	r.mu.Unlock()
}

func invalidState(operation string, state api.LifecycleState) error {
	return api.NewError(api.ErrorInvalidState, operation, fmt.Errorf("lifecycle state is %d", state))
}

var _ api.Engine = (*Runtime)(nil)

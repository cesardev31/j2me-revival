package bootstrap

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/j2me-revival/j2me-revival/api"
	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classloader"
	"github.com/j2me-revival/j2me-revival/internal/emulator/jvm"
	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
	"github.com/j2me-revival/j2me-revival/internal/storage"
	filesystemstore "github.com/j2me-revival/j2me-revival/internal/storage/filesystem"
	rmsstore "github.com/j2me-revival/j2me-revival/internal/storage/rms"
)

type realClock struct{}

func (realClock) NowMillis() int64 { return time.Now().UnixMilli() }
func (realClock) Sleep(ctx context.Context, duration time.Duration) error {
	timer := time.NewTimer(duration)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type latestFrames struct{ channel chan api.Frame }

func newLatestFrames() *latestFrames { return &latestFrames{channel: make(chan api.Frame, 1)} }
func (p *latestFrames) Publish(frame api.Frame) {
	select {
	case p.channel <- frame:
		return
	default:
	}
	select {
	case <-p.channel:
	default:
	}
	select {
	case p.channel <- frame:
	default:
	}
}

// Session is one isolated, resumable MIDlet runtime.
type Session struct {
	Name                    string
	ConstructorInstructions uint64
	StartInstructions       uint64
	PendingRunnables        int

	file      *os.File
	machine   *jvm.Machine
	loader    *classloader.ArchiveLoader
	receiver  jvm.Reference
	execution *jvm.Execution
	screen    *framebuffer.Buffer
	frames    *latestFrames
	inputs    chan inputEvent
	audio     *engineaudio.Service
}

type inputEvent struct {
	key         api.VirtualKey
	pressed     bool
	pointerKind pointerEventKind
	x           int32
	y           int32
}

type pointerEventKind uint8

const (
	pointerNone pointerEventKind = iota
	pointerPressed
	pointerDragged
	pointerReleased
)

// OpenSession constructs the MIDlet and starts startApp without owning a UI.
func OpenSession(ctx context.Context, filename string, lifecycleBudget uint64, audioSinks ...engineaudio.Sink) (*Session, error) {
	return OpenSessionWithDisplay(ctx, filename, lifecycleBudget, 240, 320, audioSinks...)
}

// OpenSessionWithDisplay constructs a MIDlet using the requested device
// framebuffer. The Canvas natives and the actual RGBA buffer share these
// dimensions so high-resolution and landscape games are not clipped.
func OpenSessionWithDisplay(ctx context.Context, filename string, lifecycleBudget uint64, displayWidth, displayHeight int, audioSinks ...engineaudio.Sink) (*Session, error) {
	storageBackend, err := defaultStorageBackend()
	if err != nil {
		return nil, err
	}
	return openSession(ctx, filename, lifecycleBudget, storageBackend, displayWidth, displayHeight, audioSinks...)
}

func openSession(ctx context.Context, filename string, lifecycleBudget uint64, storageBackend storage.Store, displayWidth, displayHeight int, audioSinks ...engineaudio.Sink) (*Session, error) {
	if lifecycleBudget == 0 {
		return nil, fmt.Errorf("lifecycle budget must be positive")
	}
	file, err := os.Open(filename)
	if err != nil {
		return nil, fmt.Errorf("open JAR: %w", err)
	}
	fail := func(err error) (*Session, error) { _ = file.Close(); return nil, err }
	info, err := file.Stat()
	if err != nil {
		return fail(fmt.Errorf("stat JAR: %w", err))
	}
	inspector := jararchive.NewInspector()
	metadata, err := inspector.Inspect(ctx, file, info.Size())
	if err != nil {
		return fail(err)
	}
	loader := classloader.NewArchiveLoader(inspector, file, info.Size())
	class, err := loader.Load(ctx, metadata.MIDletClass)
	if err != nil {
		return fail(err)
	}
	constructor, found := class.FindMethod("<init>", "()V")
	if !found {
		return fail(fmt.Errorf("%s has no default constructor", class.Name))
	}
	heap := jvm.NewHeap()
	receiver, err := heap.AllocateObject(class.Name)
	if err != nil {
		return fail(err)
	}
	properties := map[string]string{"MIDlet-Name": metadata.Name, "MIDlet-Vendor": metadata.Vendor, "MIDlet-Version": metadata.Version}
	natives := jvm.NewCLDCNativesWithDisplay(properties, realClock{}, displayWidth, displayHeight)
	resourceProvider := jararchive.NewResourceProvider(inspector, file, info.Size())
	if err := jvm.RegisterResourceNatives(natives, resourceProvider); err != nil {
		return fail(err)
	}
	rmsService, err := rmsstore.New(storageBackend, metadata.Vendor+":"+metadata.Name)
	if err != nil {
		return fail(err)
	}
	if err := jvm.RegisterRMSNatives(natives, rmsService); err != nil {
		return fail(err)
	}
	var audioSink engineaudio.Sink = engineaudio.DiscardSink{}
	if len(audioSinks) > 0 && audioSinks[0] != nil {
		audioSink = audioSinks[0]
	}
	audioService, err := engineaudio.NewService(audioSink)
	if err != nil {
		return fail(err)
	}
	media, err := jvm.NewMediaStore(audioService)
	if err != nil {
		return fail(err)
	}
	if err := jvm.RegisterMediaNatives(natives, media); err != nil {
		return fail(err)
	}
	images := jvm.NewImageStore()
	if err := jvm.RegisterLCDUIImageNatives(natives, images); err != nil {
		return fail(err)
	}
	if err := jvm.RegisterLCDUIImageResourceNative(natives, images, resourceProvider); err != nil {
		return fail(err)
	}
	screen, err := framebuffer.New(displayWidth, displayHeight)
	if err != nil {
		return fail(err)
	}
	frames := newLatestFrames()
	graphics := jvm.NewGraphicsStore()
	if err := jvm.RegisterLCDUIGraphicsNatives(natives, images, graphics, screen, frames); err != nil {
		return fail(err)
	}
	heap.RegisterSweeper(media.Sweep)
	heap.RegisterSweeper(images.Sweep)
	heap.RegisterSweeper(graphics.Sweep)
	machine := jvm.NewMachine(loader, heap, natives)
	constructorResult, err := machine.Execute(ctx, class, constructor, []jvm.Value{jvm.ReferenceValue(receiver)}, lifecycleBudget)
	if err != nil {
		return fail(err)
	}
	if constructorResult.Reason != jvm.StopReturned {
		return fail(fmt.Errorf("constructor exceeded %d instructions", lifecycleBudget))
	}
	startApp, found := class.FindMethod("startApp", "()V")
	if !found {
		return fail(fmt.Errorf("%s has no startApp()V", class.Name))
	}
	startResult, err := machine.Execute(ctx, class, startApp, []jvm.Value{jvm.ReferenceValue(receiver)}, lifecycleBudget)
	if err != nil {
		return fail(err)
	}
	if startResult.Reason != jvm.StopReturned {
		return fail(fmt.Errorf("startApp exceeded %d instructions", lifecycleBudget))
	}
	pendingRunnables := machine.PendingRunnableCount()
	runnable, ok, err := dequeuePrimaryRunnable(ctx, machine, loader)
	if err != nil {
		return fail(err)
	}
	if !ok {
		return fail(fmt.Errorf("MIDlet did not schedule a Runnable"))
	}
	runnableClassName, err := heap.ClassName(runnable)
	if err != nil {
		return fail(err)
	}
	runnableClass, err := loader.Load(ctx, runnableClassName)
	if err != nil {
		return fail(err)
	}
	runOwner, runMethod, found, err := findInheritedMethod(ctx, loader, runnableClass, "run", "()V")
	if err != nil {
		return fail(err)
	}
	if !found {
		return fail(fmt.Errorf("scheduled %s has no run()V", runnableClassName))
	}
	execution, err := machine.Start(ctx, runOwner, runMethod, []jvm.Value{jvm.ReferenceValue(runnable)})
	if err != nil {
		return fail(err)
	}
	return &Session{Name: metadata.Name, ConstructorInstructions: constructorResult.Instructions, StartInstructions: startResult.Instructions, PendingRunnables: pendingRunnables, file: file, machine: machine, loader: loader, receiver: runnable, execution: execution, screen: screen, frames: frames, inputs: make(chan inputEvent, 32), audio: audioService}, nil
}

func dequeuePrimaryRunnable(ctx context.Context, machine *jvm.Machine, loader *classloader.ArchiveLoader) (jvm.Reference, bool, error) {
	var first jvm.Reference
	for {
		runnable, ok := machine.DequeueRunnable()
		if !ok {
			if first == 0 {
				return 0, false, nil
			}
			return first, true, nil
		}
		if first == 0 {
			first = runnable
		}
		className, err := machine.Heap.ClassName(runnable)
		if err != nil {
			return 0, false, err
		}
		if runnableIsCanvas(ctx, loader, className) {
			return runnable, true, nil
		}
	}
}

func runnableIsCanvas(ctx context.Context, loader *classloader.ArchiveLoader, className string) bool {
	for current := className; current != ""; {
		if current == "javax/microedition/lcdui/Canvas" || current == "javax/microedition/lcdui/game/GameCanvas" {
			return true
		}
		if current == "javax/microedition/lcdui/Displayable" || current == "javax/microedition/midlet/MIDlet" || current == "java/lang/Object" {
			return false
		}
		class, err := loader.Load(ctx, current)
		if err != nil {
			return false
		}
		current = class.SuperName
	}
	return false
}

func findInheritedMethod(ctx context.Context, loader *classloader.ArchiveLoader, class *classfile.Class, name, descriptor string) (*classfile.Class, *classfile.Member, bool, error) {
	for current := class; current != nil; {
		if method, found := current.FindMethod(name, descriptor); found {
			return current, method, true, nil
		}
		if current.SuperName == "" {
			break
		}
		next, err := loader.Load(ctx, current.SuperName)
		if err != nil {
			return nil, nil, false, err
		}
		current = next
	}
	return class, nil, false, nil
}

func defaultStorageBackend() (storage.Store, error) {
	root := os.Getenv("J2ME_REVIVAL_DATA_DIR")
	if root == "" {
		configRoot, err := os.UserConfigDir()
		if err != nil {
			return nil, fmt.Errorf("resolve emulator data directory: %w", err)
		}
		root = filepath.Join(configRoot, "j2me-revival", "data")
	}
	backend, err := filesystemstore.New(root)
	if err != nil {
		return nil, fmt.Errorf("configure persistent storage: %w", err)
	}
	return backend, nil
}

// RunSlice advances the current Runnable without resetting its call stack.
func (s *Session) RunSlice(ctx context.Context, budget uint64) (jvm.MachineResult, error) {
	return s.execution.Run(ctx, budget)
}

// Run keeps yielding cooperatively until completion, cancellation, or error.
func (s *Session) Run(ctx context.Context, sliceBudget uint64) error {
	type scheduledExecution struct {
		execution *jvm.Execution
		wakeAt    time.Time
	}
	executions := []scheduledExecution{{execution: s.execution}}
	for {
		select {
		case input := <-s.inputs:
			if err := s.dispatchInput(ctx, input, sliceBudget); err != nil {
				return err
			}
		default:
		}
		for {
			runnable, ok := s.machine.DequeueRunnable()
			if !ok {
				break
			}
			execution, err := s.startRunnableExecution(ctx, runnable)
			if err != nil {
				return err
			}
			executions = append(executions, scheduledExecution{execution: execution})
		}
		if len(executions) == 0 {
			return nil
		}
		now := time.Now()
		ready := -1
		var earliest time.Time
		for index, scheduled := range executions {
			if scheduled.wakeAt.IsZero() || !now.Before(scheduled.wakeAt) {
				ready = index
				break
			}
			if earliest.IsZero() || scheduled.wakeAt.Before(earliest) {
				earliest = scheduled.wakeAt
			}
		}
		if ready < 0 {
			timer := time.NewTimer(time.Until(earliest))
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case input := <-s.inputs:
				timer.Stop()
				if err := s.dispatchInput(ctx, input, sliceBudget); err != nil {
					return err
				}
			case <-timer.C:
			}
			continue
		}
		if ready != 0 {
			executions[0], executions[ready] = executions[ready], executions[0]
		}
		scheduled := executions[0]
		result, err := scheduled.execution.Run(ctx, sliceBudget)
		if err != nil {
			return err
		}
		if result.Reason == jvm.StopReturned {
			executions = executions[1:]
		} else {
			if result.Reason == jvm.StopSleeping {
				scheduled.wakeAt = time.Now().Add(result.Sleep)
			} else {
				scheduled.wakeAt = time.Time{}
			}
			executions[0] = scheduled
		}
		if result.Reason != jvm.StopReturned && len(executions) > 1 {
			copy(executions, executions[1:])
			executions[len(executions)-1] = scheduled
		}
		active := make([]*jvm.Execution, len(executions))
		for index := range executions {
			active[index] = executions[index].execution
		}
		s.machine.CollectGarbage([]jvm.Reference{s.receiver}, active...)
		runtime.Gosched()
	}
}

func (s *Session) startRunnableExecution(ctx context.Context, runnable jvm.Reference) (*jvm.Execution, error) {
	className, err := s.machine.Heap.ClassName(runnable)
	if err != nil {
		return nil, err
	}
	class, err := s.loader.Load(ctx, className)
	if err != nil {
		return nil, err
	}
	owner, method, found, err := findInheritedMethod(ctx, s.loader, class, "run", "()V")
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, fmt.Errorf("scheduled %s has no run()V", className)
	}
	return s.machine.Start(ctx, owner, method, []jvm.Value{jvm.ReferenceValue(runnable)})
}

func (s *Session) PressKey(key api.VirtualKey) error {
	return s.enqueueInput(inputEvent{key: key, pressed: true})
}
func (s *Session) ReleaseKey(key api.VirtualKey) error { return s.enqueueInput(inputEvent{key: key}) }

func (s *Session) PointerPressed(x, y int32) error {
	return s.enqueuePointer(pointerPressed, x, y)
}

func (s *Session) PointerDragged(x, y int32) error {
	return s.enqueuePointer(pointerDragged, x, y)
}

func (s *Session) PointerReleased(x, y int32) error {
	return s.enqueuePointer(pointerReleased, x, y)
}

func (s *Session) enqueuePointer(kind pointerEventKind, x, y int32) error {
	width, height := s.screen.Dimensions()
	if x < 0 || y < 0 || int(x) >= width || int(y) >= height {
		return fmt.Errorf("pointer coordinates %d,%d are outside %dx%d", x, y, width, height)
	}
	select {
	case s.inputs <- inputEvent{pointerKind: kind, x: x, y: y}:
		return nil
	default:
		return fmt.Errorf("input queue is full")
	}
}

func (s *Session) enqueueInput(input inputEvent) error {
	if _, ok := javaKeyCode(input.key); !ok {
		return fmt.Errorf("unsupported virtual key %d", input.key)
	}
	select {
	case s.inputs <- input:
		return nil
	default:
		return fmt.Errorf("input queue is full")
	}
}

func (s *Session) dispatchInput(ctx context.Context, input inputEvent, budget uint64) error {
	if input.pointerKind != pointerNone {
		return s.dispatchPointer(ctx, input, budget)
	}
	name := "keyReleased"
	if input.pressed {
		name = "keyPressed"
	}
	class, method, err := resolveApplicationMethod(ctx, s.loader, s.receiver, s.machine.Heap, name, "(I)V")
	if err != nil {
		return err
	}
	code, _ := javaKeyCode(input.key)
	execution, err := s.machine.Start(ctx, class, method, []jvm.Value{jvm.ReferenceValue(s.receiver), jvm.IntValue(code)})
	if err != nil {
		return err
	}
	for {
		result, err := execution.Run(ctx, budget)
		if err != nil {
			return err
		}
		if result.Reason == jvm.StopReturned {
			return nil
		}
		if result.Reason == jvm.StopSleeping {
			timer := time.NewTimer(result.Sleep)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}

func (s *Session) dispatchPointer(ctx context.Context, input inputEvent, budget uint64) error {
	name := "pointerPressed"
	switch input.pointerKind {
	case pointerDragged:
		name = "pointerDragged"
	case pointerReleased:
		name = "pointerReleased"
	}
	class, method, err := resolveApplicationMethod(ctx, s.loader, s.receiver, s.machine.Heap, name, "(II)V")
	if err != nil {
		// Pointer callbacks are optional in MIDP. Clicking a non-touch game must
		// not terminate its session merely because it has no handler.
		return nil
	}
	execution, err := s.machine.Start(ctx, class, method, []jvm.Value{
		jvm.ReferenceValue(s.receiver), jvm.IntValue(input.x), jvm.IntValue(input.y),
	})
	if err != nil {
		return err
	}
	for {
		result, err := execution.Run(ctx, budget)
		if err != nil {
			return err
		}
		if result.Reason == jvm.StopReturned {
			return nil
		}
		if result.Reason == jvm.StopSleeping {
			timer := time.NewTimer(result.Sleep)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}
	}
}

func resolveApplicationMethod(ctx context.Context, loader *classloader.ArchiveLoader, receiver jvm.Reference, heap *jvm.Heap, name, descriptor string) (*classfile.Class, *classfile.Member, error) {
	className, err := heap.ClassName(receiver)
	if err != nil {
		return nil, nil, err
	}
	for className != "" && className[:min(len(className), 5)] != "java/" && className[:min(len(className), 6)] != "javax/" {
		class, err := loader.Load(ctx, className)
		if err != nil {
			return nil, nil, err
		}
		if method, found := class.FindMethod(name, descriptor); found {
			return class, method, nil
		}
		className = class.SuperName
	}
	return nil, nil, fmt.Errorf("input handler %s%s not found", name, descriptor)
}

func javaKeyCode(key api.VirtualKey) (int32, bool) {
	switch key {
	case api.Key0, api.Key1, api.Key2, api.Key3, api.Key4, api.Key5, api.Key6, api.Key7, api.Key8, api.Key9:
		return int32('0') + int32(key-api.Key0), true
	case api.KeyStar:
		return '*', true
	case api.KeyPound:
		return '#', true
	case api.KeyUp:
		return -1, true
	case api.KeyDown:
		return -2, true
	case api.KeyLeft:
		return -3, true
	case api.KeyRight:
		return -4, true
	case api.KeyFire:
		return -5, true
	case api.KeySoft1:
		return -6, true
	case api.KeySoft2:
		return -7, true
	case api.KeyClear:
		return -8, true
	default:
		return 0, false
	}
}

// Frames emits the newest completed framebuffer without blocking emulation.
func (s *Session) Frames() <-chan api.Frame { return s.frames.channel }

func (s *Session) Snapshot() (api.Frame, error) { return s.screen.Snapshot() }

func (s *Session) AudioStats() (uint64, uint64, string) { return s.audio.Stats() }

func (s *Session) Close() error { return s.file.Close() }

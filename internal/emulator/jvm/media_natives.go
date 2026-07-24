package jvm

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
)

const (
	playerUnrealized = 100
	playerRealized   = 200
	playerPrefetched = 300
	playerStarted    = 400
)

type mediaPlayer struct {
	contentType string
	encoded     []byte
	state       int32
	level       int
	listener    Reference
	generation  uint64
	loopCount   int32
	mediaTime   int64
}

// MediaStore owns Java Player state and delegates only normalized playback to
// the independent audio service.
type MediaStore struct {
	mu             sync.Mutex
	service        *engineaudio.Service
	players        map[Reference]*mediaPlayer
	controls       map[Reference]Reference
	playerControls map[Reference]Reference
}

var (
	mediaListenerKey = FieldKey{Owner: "j2me/internal/MediaStore", Name: "listener", Descriptor: "Ljavax/microedition/media/PlayerListener;"}
	mediaControlKey  = FieldKey{Owner: "j2me/internal/MediaStore", Name: "control", Descriptor: "Ljavax/microedition/media/Control;"}
	mediaPlayerKey   = FieldKey{Owner: "j2me/internal/MediaStore", Name: "player", Descriptor: "Ljavax/microedition/media/Player;"}
)

func NewMediaStore(service *engineaudio.Service) (*MediaStore, error) {
	if service == nil {
		return nil, fmt.Errorf("audio service is required")
	}
	return &MediaStore{service: service, players: make(map[Reference]*mediaPlayer), controls: make(map[Reference]Reference), playerControls: make(map[Reference]Reference)}, nil
}

func (m *MediaStore) Sweep(dead []Reference) {
	deadSet := make(map[Reference]struct{}, len(dead))
	for _, reference := range dead {
		deadSet[reference] = struct{}{}
	}
	m.mu.Lock()
	for reference := range deadSet {
		delete(m.players, reference)
		delete(m.controls, reference)
		delete(m.playerControls, reference)
	}
	for player, control := range m.playerControls {
		_, playerDead := deadSet[player]
		_, controlDead := deadSet[control]
		if playerDead || controlDead {
			delete(m.playerControls, player)
			delete(m.controls, control)
		}
	}
	m.mu.Unlock()
}

func RegisterMediaNatives(registry *NativeRegistry, media *MediaStore) error {
	if registry == nil || media == nil {
		return fmt.Errorf("native registry and media store are required")
	}
	register := func(key MethodKey, method NativeMethod) error { return registry.Register(key, method) }
	if err := register(MethodKey{"javax/microedition/media/Manager", "createPlayer", "(Ljava/io/InputStream;Ljava/lang/String;)Ljavax/microedition/media/Player;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		stream, _ := arguments[0].Reference()
		contents, err := machine.Heap.RemainingInputStream(stream)
		if err != nil {
			return NativeResult{}, err
		}
		typeReference, _ := arguments[1].Reference()
		contentType, err := machine.Heap.String(typeReference)
		if err != nil {
			return NativeResult{}, err
		}
		reference, err := machine.Heap.AllocateObject("javax/microedition/media/Player")
		if err != nil {
			return NativeResult{}, err
		}
		media.mu.Lock()
		media.players[reference] = &mediaPlayer{contentType: contentType, encoded: contents, state: playerUnrealized, level: 100, loopCount: 1}
		media.mu.Unlock()
		return NativeResult{Value: ReferenceValue(reference), HasValue: true}, nil
	}); err != nil {
		return err
	}
	for name, state := range map[string]int32{"realize": playerRealized, "prefetch": playerPrefetched} {
		if err := register(MethodKey{"javax/microedition/media/Player", name, "()V"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			media.mu.Lock()
			defer media.mu.Unlock()
			player := media.players[receiver]
			if player == nil {
				return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
			}
			if player.state < state {
				player.state = state
			}
			return NativeResult{}, nil
		}); err != nil {
			return err
		}
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "start", "()V"}, func(ctx context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		media.mu.Lock()
		player := media.players[receiver]
		if player == nil {
			media.mu.Unlock()
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		contentType, encoded, level := player.contentType, append([]byte(nil), player.encoded...), player.level
		media.mu.Unlock()
		duration, err := media.service.Play(ctx, contentType, encoded, level)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "javax/microedition/media/MediaException", Message: err.Error()}
		}
		media.mu.Lock()
		player.state = playerStarted
		player.generation++
		generation := player.generation
		media.mu.Unlock()
		media.scheduleCompletion(ctx, receiver, generation, duration)
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "stop", "()V"}, func(ctx context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		if err := media.service.Stop(ctx); err != nil {
			return NativeResult{}, &JavaException{ClassName: "javax/microedition/media/MediaException", Message: err.Error()}
		}
		media.mu.Lock()
		if player := media.players[receiver]; player != nil && player.state == playerStarted {
			player.state = playerPrefetched
			player.generation++
		}
		media.mu.Unlock()
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "deallocate", "()V"}, func(ctx context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		media.mu.Lock()
		player := media.players[receiver]
		if player == nil {
			media.mu.Unlock()
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		wasStarted := player.state == playerStarted
		player.state = playerRealized
		player.generation++
		media.mu.Unlock()
		if wasStarted {
			if err := media.service.Stop(ctx); err != nil {
				return NativeResult{}, &JavaException{ClassName: "javax/microedition/media/MediaException", Message: err.Error()}
			}
		}
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "close", "()V"}, func(ctx context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		media.mu.Lock()
		player := media.players[receiver]
		if player == nil {
			media.mu.Unlock()
			return NativeResult{}, nil
		}
		wasStarted := player.state == playerStarted
		player.state = 0
		player.generation++
		media.mu.Unlock()
		if wasStarted {
			if err := media.service.Stop(ctx); err != nil {
				return NativeResult{}, &JavaException{ClassName: "javax/microedition/media/MediaException", Message: err.Error()}
			}
		}
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "getState", "()I"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		media.mu.Lock()
		defer media.mu.Unlock()
		player := media.players[receiver]
		if player == nil {
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		return NativeResult{Value: IntValue(player.state), HasValue: true}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "setLoopCount", "(I)V"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		count, _ := arguments[0].Int32()
		if count == 0 || count < -1 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "invalid Player loop count"}
		}
		media.mu.Lock()
		defer media.mu.Unlock()
		player := media.players[receiver]
		if player == nil {
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		if player.state == playerStarted {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalStateException", Message: "cannot change loop count while started"}
		}
		player.loopCount = count
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "setMediaTime", "(J)J"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		position, _ := arguments[0].Int64()
		if position < 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "negative media time"}
		}
		media.mu.Lock()
		defer media.mu.Unlock()
		player := media.players[receiver]
		if player == nil {
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		player.mediaTime = position
		return NativeResult{Value: LongValue(position), HasValue: true}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "getMediaTime", "()J"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		media.mu.Lock()
		defer media.mu.Unlock()
		player := media.players[receiver]
		if player == nil {
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		return NativeResult{Value: LongValue(player.mediaTime), HasValue: true}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "getDuration", "()J"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		media.mu.Lock()
		defer media.mu.Unlock()
		if media.players[receiver] == nil {
			return NativeResult{}, fmt.Errorf("unknown Player reference %d", receiver)
		}
		// TIME_UNKNOWN from the MMAPI contract. The decoded duration becomes
		// known only after the host audio service starts playback.
		return NativeResult{Value: LongValue(-1), HasValue: true}, nil
	}); err != nil {
		return err
	}
	if err := register(MethodKey{"javax/microedition/media/Player", "addPlayerListener", "(Ljavax/microedition/media/PlayerListener;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		listener, _ := arguments[0].Reference()
		if err := machine.Heap.PutField(receiver, mediaListenerKey, ReferenceValue(listener)); err != nil {
			return NativeResult{}, err
		}
		media.mu.Lock()
		if player := media.players[receiver]; player != nil {
			player.listener = listener
		}
		media.mu.Unlock()
		return NativeResult{}, nil
	}); err != nil {
		return err
	}
	getControl := func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		nameReference, _ := arguments[0].Reference()
		name, err := machine.Heap.String(nameReference)
		if err != nil {
			return NativeResult{}, err
		}
		if !strings.Contains(name, "VolumeControl") {
			return NativeResult{Value: ReferenceValue(0), HasValue: true}, nil
		}
		media.mu.Lock()
		control := media.playerControls[receiver]
		media.mu.Unlock()
		if control != 0 {
			return NativeResult{Value: ReferenceValue(control), HasValue: true}, nil
		}
		control, err = machine.Heap.AllocateObject("javax/microedition/media/control/VolumeControl")
		if err != nil {
			return NativeResult{}, err
		}
		if err := machine.Heap.PutField(receiver, mediaControlKey, ReferenceValue(control)); err != nil {
			return NativeResult{}, err
		}
		if err := machine.Heap.PutField(control, mediaPlayerKey, ReferenceValue(receiver)); err != nil {
			return NativeResult{}, err
		}
		media.mu.Lock()
		media.controls[control] = receiver
		media.playerControls[receiver] = control
		media.mu.Unlock()
		return NativeResult{Value: ReferenceValue(control), HasValue: true}, nil
	}
	for _, owner := range []string{"javax/microedition/media/Controllable", "javax/microedition/media/Player"} {
		if err := register(MethodKey{owner, "getControl", "(Ljava/lang/String;)Ljavax/microedition/media/Control;"}, getControl); err != nil {
			return err
		}
	}
	return register(MethodKey{"javax/microedition/media/control/VolumeControl", "setLevel", "(I)I"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		level, _ := arguments[0].Int32()
		if level < 0 || level > 100 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "volume outside 0..100"}
		}
		media.mu.Lock()
		playerReference := media.controls[receiver]
		if player := media.players[playerReference]; player != nil {
			player.level = int(level)
		}
		media.mu.Unlock()
		return NativeResult{Value: IntValue(level), HasValue: true}, nil
	})
}

func (m *MediaStore) scheduleCompletion(ctx context.Context, reference Reference, generation uint64, duration time.Duration) {
	go func() {
		timer := time.NewTimer(duration)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		m.markCompleted(reference, generation)
	}()
}

func (m *MediaStore) markCompleted(reference Reference, generation uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	player := m.players[reference]
	if player != nil && player.state == playerStarted && player.generation == generation {
		player.state = playerPrefetched
	}
}

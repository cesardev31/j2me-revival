package jvm

import (
	"context"
	"testing"

	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
)

func TestMediaCompletionDoesNotFinishRestartedPlayer(t *testing.T) {
	media := &MediaStore{players: map[Reference]*mediaPlayer{
		1: {state: playerStarted, generation: 2},
	}}
	media.markCompleted(1, 1)
	if media.players[1].state != playerStarted {
		t.Fatal("stale completion changed the restarted player")
	}
	media.markCompleted(1, 2)
	if media.players[1].state != playerPrefetched {
		t.Fatal("current playback did not return to PREFETCHED")
	}
}

func TestPlayerGetControlReturnsAssociatedVolumeControl(t *testing.T) {
	service, err := engineaudio.NewService(engineaudio.DiscardSink{})
	if err != nil {
		t.Fatal(err)
	}
	media, err := NewMediaStore(service)
	if err != nil {
		t.Fatal(err)
	}
	registry := NewNativeRegistry()
	if err := RegisterMediaNatives(registry, media); err != nil {
		t.Fatal(err)
	}
	heap := NewHeap()
	machine := NewMachine(nil, heap, registry)
	player, _ := heap.AllocateObject("javax/microedition/media/Player")
	media.players[player] = &mediaPlayer{level: 100}
	name := heap.AllocateString("VolumeControl")
	getControl, found := registry.lookup(MethodKey{"javax/microedition/media/Player", "getControl", "(Ljava/lang/String;)Ljavax/microedition/media/Control;"})
	if !found {
		t.Fatal("Player.getControl was not registered")
	}
	result, err := getControl(context.Background(), machine, player, []Value{ReferenceValue(name)})
	if err != nil {
		t.Fatal(err)
	}
	control, _ := result.Value.Reference()
	if control == 0 || media.controls[control] != player {
		t.Fatalf("control %d is not associated with player %d", control, player)
	}
	again, err := getControl(context.Background(), machine, player, []Value{ReferenceValue(name)})
	if err != nil {
		t.Fatal(err)
	}
	againControl, _ := again.Value.Reference()
	if againControl != control {
		t.Fatalf("getControl allocated %d then %d", control, againControl)
	}
}

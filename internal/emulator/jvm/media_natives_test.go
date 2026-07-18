package jvm

import "testing"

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

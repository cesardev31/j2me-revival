package api_test

import (
	"errors"
	"testing"

	"github.com/j2me-revival/j2me-revival/api"
)

func TestErrorPreservesCause(t *testing.T) {
	cause := errors.New("disk unavailable")
	err := api.NewError(api.ErrorIO, "load jar", cause)

	if !errors.Is(err, cause) {
		t.Fatal("classified error must preserve its cause")
	}
}

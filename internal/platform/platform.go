// Package platform defines the narrow boundary implemented by host adapters.
package platform

import (
	"github.com/j2me-revival/j2me-revival/internal/resources"
	"github.com/j2me-revival/j2me-revival/internal/storage"
)

// Services groups platform capabilities supplied during composition.
type Services interface {
	Storage() storage.Store
	Resources() resources.Provider
}

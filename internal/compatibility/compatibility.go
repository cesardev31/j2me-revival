// Package compatibility models device and game compatibility decisions.
package compatibility

import "github.com/j2me-revival/j2me-revival/api"

// Report contains compatibility findings without prescribing UI presentation.
type Report struct{ Issues []string }

// Checker evaluates declared requirements against an emulated device profile.
type Checker interface {
	Check(api.GameMetadata) (Report, error)
}

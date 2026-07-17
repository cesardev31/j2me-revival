// Package metadata merges and validates package metadata from multiple sources.
package metadata

import "github.com/j2me-revival/j2me-revival/api"

// Merger combines metadata using an explicit precedence policy.
type Merger interface {
	Merge(jar, jad api.GameMetadata) (api.GameMetadata, error)
}

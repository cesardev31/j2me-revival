// Package jvm defines the lifecycle boundary of the future Java virtual machine.
package jvm

import "context"

// Runtime owns Java-level execution while remaining independent of host UI.
type Runtime interface {
	Initialize(context.Context) error
	Step(context.Context) error
	Reset(context.Context) error
	Close(context.Context) error
}

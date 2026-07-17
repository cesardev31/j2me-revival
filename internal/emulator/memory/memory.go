// Package memory defines address-space contracts for the future VM.
package memory

// Space abstracts bounded virtual-machine memory.
type Space interface {
	Read(address uint64, destination []byte) (int, error)
	Write(address uint64, source []byte) (int, error)
	Size() uint64
	Reset() error
}

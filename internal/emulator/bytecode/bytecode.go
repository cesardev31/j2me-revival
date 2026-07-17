// Package bytecode defines decoding contracts for Java bytecode.
package bytecode

// Instruction is a decoded operation with its original byte offset.
type Instruction struct {
	Offset   uint32
	Opcode   byte
	Operands []byte
}

// Decoder converts method bytecode into individual instructions.
type Decoder interface {
	Decode(code []byte, offset uint32) (Instruction, error)
}

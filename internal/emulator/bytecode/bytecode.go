// Package bytecode defines decoding contracts for Java bytecode.
package bytecode

import "fmt"

// Instruction is a decoded operation with its original byte offset.
type Instruction struct {
	Offset   uint32
	Opcode   byte
	Mnemonic string
	Operands []byte
}

// Size returns the encoded instruction length in bytes.
func (i Instruction) Size() uint32 { return uint32(1 + len(i.Operands)) }

// Decoder converts method bytecode into individual instructions.
type Decoder interface {
	Decode(code []byte, offset uint32) (Instruction, error)
}

// StandardDecoder decodes classic JVM instructions, including aligned switch
// instructions and the wide prefix used by old Java ME class files.
type StandardDecoder struct{}

// Decode parses one instruction beginning at offset.
func (StandardDecoder) Decode(code []byte, offset uint32) (Instruction, error) {
	if uint64(offset) >= uint64(len(code)) {
		return Instruction{}, fmt.Errorf("bytecode offset %d is out of range", offset)
	}
	opcode := code[offset]
	operandCount, err := operandCount(code, offset, opcode)
	if err != nil {
		return Instruction{}, err
	}
	end := uint64(offset) + 1 + uint64(operandCount)
	if end > uint64(len(code)) {
		return Instruction{}, fmt.Errorf("truncated %s at offset %d", mnemonic(opcode), offset)
	}
	// Method bytecode is immutable while executing, so retaining this slice is
	// safe and avoids one allocation for every interpreted instruction.
	operands := code[offset+1 : uint32(end)]
	return Instruction{Offset: offset, Opcode: opcode, Mnemonic: mnemonic(opcode), Operands: operands}, nil
}

// DecodeAll parses an entire method and rejects partial trailing instructions.
func DecodeAll(code []byte) ([]Instruction, error) {
	decoder := StandardDecoder{}
	instructions := make([]Instruction, 0)
	for offset := uint32(0); offset < uint32(len(code)); {
		instruction, err := decoder.Decode(code, offset)
		if err != nil {
			return nil, err
		}
		instructions = append(instructions, instruction)
		offset += instruction.Size()
	}
	return instructions, nil
}

func operandCount(code []byte, offset uint32, opcode byte) (uint32, error) {
	switch {
	case opcode == 0x10, opcode == 0x12, opcode >= 0x15 && opcode <= 0x19,
		opcode >= 0x36 && opcode <= 0x3a, opcode == 0xa9, opcode == 0xbc:
		return 1, nil
	case opcode == 0x11, opcode == 0x13, opcode == 0x14, opcode == 0x84,
		opcode >= 0x99 && opcode <= 0xa8, opcode >= 0xb2 && opcode <= 0xb8,
		opcode == 0xbb, opcode == 0xbd, opcode == 0xc0, opcode == 0xc1,
		opcode == 0xc6, opcode == 0xc7:
		return 2, nil
	case opcode == 0xc5:
		return 3, nil
	case opcode == 0xb9, opcode == 0xba, opcode == 0xc8, opcode == 0xc9:
		return 4, nil
	case opcode == 0xaa:
		return tableSwitchSize(code, offset)
	case opcode == 0xab:
		return lookupSwitchSize(code, offset)
	case opcode == 0xc4:
		return wideSize(code, offset)
	case opcode > 0xc9:
		return 0, fmt.Errorf("reserved or unsupported opcode 0x%02x at offset %d", opcode, offset)
	default:
		return 0, nil
	}
}

func tableSwitchSize(code []byte, offset uint32) (uint32, error) {
	padding := (4 - ((offset + 1) % 4)) % 4
	base := uint64(offset) + 1 + uint64(padding)
	if base+12 > uint64(len(code)) {
		return 0, fmt.Errorf("truncated tableswitch at offset %d", offset)
	}
	low := readInt32(code[base+4 : base+8])
	high := readInt32(code[base+8 : base+12])
	if high < low {
		return 0, fmt.Errorf("invalid tableswitch range %d..%d at offset %d", low, high, offset)
	}
	entries := uint64(int64(high) - int64(low) + 1)
	size := uint64(padding) + 12 + entries*4
	if uint64(offset)+1+size > uint64(len(code)) {
		return 0, fmt.Errorf("truncated tableswitch entries at offset %d", offset)
	}
	return uint32(size), nil
}

func lookupSwitchSize(code []byte, offset uint32) (uint32, error) {
	padding := (4 - ((offset + 1) % 4)) % 4
	base := uint64(offset) + 1 + uint64(padding)
	if base+8 > uint64(len(code)) {
		return 0, fmt.Errorf("truncated lookupswitch at offset %d", offset)
	}
	pairs := readInt32(code[base+4 : base+8])
	if pairs < 0 {
		return 0, fmt.Errorf("negative lookupswitch pair count at offset %d", offset)
	}
	size := uint64(padding) + 8 + uint64(pairs)*8
	if uint64(offset)+1+size > uint64(len(code)) {
		return 0, fmt.Errorf("truncated lookupswitch pairs at offset %d", offset)
	}
	return uint32(size), nil
}

func wideSize(code []byte, offset uint32) (uint32, error) {
	if uint64(offset)+2 > uint64(len(code)) {
		return 0, fmt.Errorf("truncated wide at offset %d", offset)
	}
	modified := code[offset+1]
	if modified == 0x84 {
		return 5, nil
	}
	if modified >= 0x15 && modified <= 0x19 || modified >= 0x36 && modified <= 0x3a || modified == 0xa9 {
		return 3, nil
	}
	return 0, fmt.Errorf("invalid wide opcode 0x%02x at offset %d", modified, offset)
}

func readInt32(data []byte) int32 {
	return int32(uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3]))
}

func mnemonic(opcode byte) string {
	if name, ok := mnemonics[opcode]; ok {
		return name
	}
	return fmt.Sprintf("opcode_0x%02x", opcode)
}

var mnemonics = map[byte]string{
	0x00: "nop", 0x01: "aconst_null", 0x02: "iconst_m1", 0x03: "iconst_0",
	0x04: "iconst_1", 0x05: "iconst_2", 0x06: "iconst_3", 0x07: "iconst_4",
	0x08: "iconst_5", 0x09: "lconst_0", 0x0a: "lconst_1", 0x0b: "fconst_0", 0x0c: "fconst_1", 0x0d: "fconst_2", 0x0e: "dconst_0", 0x0f: "dconst_1", 0x10: "bipush",
	0x11: "sipush", 0x12: "ldc", 0x13: "ldc_w", 0x14: "ldc2_w",
	0x15: "iload", 0x16: "lload", 0x17: "fload", 0x18: "dload", 0x19: "aload", 0x1a: "iload_0",
	0x1b: "iload_1", 0x1c: "iload_2", 0x1d: "iload_3", 0x2a: "aload_0",
	0x1e: "lload_0", 0x1f: "lload_1", 0x20: "lload_2", 0x21: "lload_3", 0x22: "fload_0", 0x23: "fload_1", 0x24: "fload_2", 0x25: "fload_3", 0x26: "dload_0", 0x27: "dload_1", 0x28: "dload_2", 0x29: "dload_3",
	0x2b: "aload_1", 0x2c: "aload_2", 0x2d: "aload_3", 0x2e: "iaload", 0x2f: "laload", 0x30: "faload", 0x31: "daload",
	0x32: "aaload", 0x33: "baload", 0x36: "istore", 0x37: "lstore", 0x38: "fstore", 0x39: "dstore", 0x3a: "astore",
	0x3b: "istore_0", 0x3c: "istore_1", 0x3d: "istore_2", 0x3e: "istore_3",
	0x4b: "astore_0", 0x4c: "astore_1", 0x4d: "astore_2", 0x4e: "astore_3",
	0x3f: "lstore_0", 0x40: "lstore_1", 0x41: "lstore_2", 0x42: "lstore_3", 0x43: "fstore_0", 0x44: "fstore_1", 0x45: "fstore_2", 0x46: "fstore_3", 0x47: "dstore_0", 0x48: "dstore_1", 0x49: "dstore_2", 0x4a: "dstore_3",
	0x4f: "iastore", 0x50: "lastore", 0x51: "fastore", 0x52: "dastore", 0x53: "aastore", 0x54: "bastore", 0x57: "pop",
	0x58: "pop2", 0x59: "dup", 0x5a: "dup_x1", 0x5b: "dup_x2",
	0x60: "iadd", 0x61: "ladd", 0x62: "fadd", 0x63: "dadd", 0x64: "isub", 0x65: "lsub", 0x66: "fsub", 0x67: "dsub", 0x68: "imul", 0x69: "lmul", 0x6a: "fmul", 0x6b: "dmul",
	0x6c: "idiv", 0x6d: "ldiv", 0x6e: "fdiv", 0x6f: "ddiv", 0x70: "irem", 0x71: "lrem", 0x72: "frem", 0x73: "drem", 0x74: "ineg", 0x75: "lneg", 0x76: "fneg", 0x77: "dneg", 0x78: "ishl",
	0x7a: "ishr", 0x7c: "iushr", 0x7e: "iand", 0x80: "ior",
	0x82: "ixor", 0x84: "iinc", 0x85: "i2l", 0x86: "i2f", 0x87: "i2d", 0x88: "l2i", 0x89: "l2f", 0x8a: "l2d", 0x8b: "f2i", 0x8c: "f2l", 0x8d: "f2d", 0x8e: "d2i", 0x8f: "d2l", 0x90: "d2f",
	0x91: "i2b", 0x93: "i2s", 0x94: "lcmp", 0x95: "fcmpl", 0x96: "fcmpg", 0x97: "dcmpl", 0x98: "dcmpg", 0x99: "ifeq",
	0x9a: "ifne", 0x9b: "iflt", 0x9c: "ifge", 0x9d: "ifgt",
	0x9e: "ifle", 0x9f: "if_icmpeq", 0xa0: "if_icmpne", 0xa1: "if_icmplt",
	0xa2: "if_icmpge", 0xa3: "if_icmpgt", 0xa4: "if_icmple", 0xa5: "if_acmpeq",
	0xa6: "if_acmpne", 0xa7: "goto", 0xaa: "tableswitch", 0xab: "lookupswitch",
	0xac: "ireturn", 0xad: "lreturn", 0xae: "freturn", 0xaf: "dreturn", 0xb0: "areturn", 0xb1: "return",
	0xb2: "getstatic", 0xb3: "putstatic", 0xb4: "getfield", 0xb5: "putfield",
	0xb6: "invokevirtual", 0xb7: "invokespecial", 0xb8: "invokestatic", 0xb9: "invokeinterface",
	0xbb: "new", 0xbc: "newarray", 0xbd: "anewarray", 0xbe: "arraylength",
	0xbf: "athrow", 0xc0: "checkcast", 0xc1: "instanceof", 0xc2: "monitorenter", 0xc3: "monitorexit", 0xc4: "wide",
	0xc5: "multianewarray", 0xc6: "ifnull", 0xc7: "ifnonnull", 0xc8: "goto_w",
}

var _ Decoder = StandardDecoder{}

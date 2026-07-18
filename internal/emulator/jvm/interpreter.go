package jvm

import (
	"context"
	"fmt"
	"math"

	"github.com/j2me-revival/j2me-revival/internal/emulator/bytecode"
)

// StopReason explains why Execute yielded control.
type StopReason uint8

const (
	StopBudgetExhausted StopReason = iota + 1
	StopReturned
	StopSleeping
)

// ExecutionResult describes a bounded interpreter slice.
type ExecutionResult struct {
	Reason       StopReason
	Instructions uint64
}

// UnsupportedOpcodeError marks an instruction whose runtime semantics have not
// been implemented yet, while retaining its exact method position.
type UnsupportedOpcodeError struct {
	Owner    string
	Method   string
	PC       uint32
	Opcode   byte
	Mnemonic string
}

func (e *UnsupportedOpcodeError) Error() string {
	return fmt.Sprintf("unsupported opcode %s (0x%02x) at %s.%s pc=%d", e.Mnemonic, e.Opcode, e.Owner, e.Method, e.PC)
}

// Interpreter executes verified CLDC bytecode one bounded slice at a time.
type Interpreter struct{ decoder bytecode.Decoder }

func NewInterpreter() *Interpreter { return &Interpreter{decoder: bytecode.StandardDecoder{}} }

// Execute runs at most budget instructions and never hides a cooperative yield.
func (i *Interpreter) Execute(ctx context.Context, frame *Frame, budget uint64) (ExecutionResult, error) {
	if frame == nil || frame.Method == nil || frame.Method.Code == nil {
		return ExecutionResult{}, fmt.Errorf("valid frame is required")
	}
	if budget == 0 {
		return ExecutionResult{}, fmt.Errorf("instruction budget must be positive")
	}
	if frame.returned {
		return ExecutionResult{Reason: StopReturned}, nil
	}
	for executed := uint64(0); executed < budget; executed++ {
		if err := ctx.Err(); err != nil {
			return ExecutionResult{Instructions: executed}, err
		}
		if err := i.step(frame); err != nil {
			return ExecutionResult{Instructions: executed}, err
		}
		if frame.returned {
			return ExecutionResult{Reason: StopReturned, Instructions: executed + 1}, nil
		}
	}
	return ExecutionResult{Reason: StopBudgetExhausted, Instructions: budget}, nil
}

func (i *Interpreter) step(frame *Frame) error {
	code := frame.Method.Code.Bytecode
	instruction, err := i.decoder.Decode(code, frame.pc)
	if err != nil {
		return fmt.Errorf("decode %s.%s pc=%d: %w", frame.Class.Name, frame.Method.Name, frame.pc, err)
	}
	return i.stepDecoded(frame, instruction)
}

// stepDecoded executes an instruction already decoded by Machine.Run. Keeping
// this entry point avoids decoding every non-runtime opcode twice.
func (i *Interpreter) stepDecoded(frame *Frame, instruction bytecode.Instruction) error {
	code := frame.Method.Code.Bytecode
	var err error
	nextPC := frame.pc + instruction.Size()
	fail := func(err error) error {
		return fmt.Errorf("execute %s.%s pc=%d %s: %w", frame.Class.Name, frame.Method.Name, frame.pc, instruction.Mnemonic, err)
	}

	switch opcode := instruction.Opcode; {
	case opcode == 0x00: // nop
	case opcode == 0x01:
		err = frame.push(ReferenceValue(0))
	case opcode >= 0x02 && opcode <= 0x08:
		err = frame.push(IntValue(int32(opcode) - 3))
	case opcode == 0x09 || opcode == 0x0a:
		err = frame.push(LongValue(int64(opcode - 0x09)))
	case opcode >= 0x0b && opcode <= 0x0d:
		err = frame.push(FloatValue(float32(opcode - 0x0b)))
	case opcode == 0x0e || opcode == 0x0f:
		err = frame.push(DoubleValue(float64(opcode - 0x0e)))
	case opcode == 0x10:
		err = frame.push(IntValue(int32(int8(instruction.Operands[0]))))
	case opcode == 0x11:
		err = frame.push(IntValue(int32(readInt16(instruction.Operands))))
	case opcode >= 0x15 && opcode <= 0x19:
		err = load(frame, uint16(instruction.Operands[0]), loadKind(opcode))
	case opcode >= 0x1a && opcode <= 0x1d:
		err = load(frame, uint16(opcode-0x1a), ValueInt)
	case opcode >= 0x1e && opcode <= 0x21:
		err = load(frame, uint16(opcode-0x1e), ValueLong)
	case opcode >= 0x22 && opcode <= 0x25:
		err = load(frame, uint16(opcode-0x22), ValueFloat)
	case opcode >= 0x26 && opcode <= 0x29:
		err = load(frame, uint16(opcode-0x26), ValueDouble)
	case opcode >= 0x2a && opcode <= 0x2d:
		err = load(frame, uint16(opcode-0x2a), ValueReference)
	case opcode >= 0x36 && opcode <= 0x3a:
		err = store(frame, uint16(instruction.Operands[0]), storeKind(opcode))
	case opcode >= 0x3b && opcode <= 0x3e:
		err = store(frame, uint16(opcode-0x3b), ValueInt)
	case opcode >= 0x3f && opcode <= 0x42:
		err = store(frame, uint16(opcode-0x3f), ValueLong)
	case opcode >= 0x43 && opcode <= 0x46:
		err = store(frame, uint16(opcode-0x43), ValueFloat)
	case opcode >= 0x47 && opcode <= 0x4a:
		err = store(frame, uint16(opcode-0x47), ValueDouble)
	case opcode >= 0x4b && opcode <= 0x4e:
		err = store(frame, uint16(opcode-0x4b), ValueReference)
	case opcode == 0x57:
		err = popCategoryOne(frame)
	case opcode == 0x58:
		err = popTwoSlots(frame)
	case opcode == 0x59:
		err = duplicate(frame)
	case opcode == 0x5a:
		err = duplicateX1(frame)
	case opcode == 0x5b:
		err = duplicateX2(frame)
	case opcode == 0x5c:
		err = duplicateTwo(frame)
	case opcode == 0x60 || opcode == 0x64 || opcode == 0x68 || opcode == 0x6c || opcode == 0x70 || opcode == 0x7e || opcode == 0x80 || opcode == 0x82:
		err = integerBinary(frame, opcode)
	case opcode == 0x61 || opcode == 0x65 || opcode == 0x69 || opcode == 0x6d || opcode == 0x71 || opcode == 0x7f || opcode == 0x81 || opcode == 0x83:
		err = longBinary(frame, opcode)
	case opcode == 0x62 || opcode == 0x66 || opcode == 0x6a || opcode == 0x6e || opcode == 0x72:
		err = floatBinary(frame, opcode)
	case opcode == 0x63 || opcode == 0x67 || opcode == 0x6b || opcode == 0x6f || opcode == 0x73:
		err = doubleBinary(frame, opcode)
	case opcode == 0x74:
		err = integerUnary(frame, func(value int32) int32 { return -value })
	case opcode == 0x75:
		err = longUnary(frame, func(value int64) int64 { return -value })
	case opcode == 0x76:
		err = floatUnary(frame, func(value float32) float32 { return -value })
	case opcode == 0x77:
		err = doubleUnary(frame, func(value float64) float64 { return -value })
	case opcode == 0x78 || opcode == 0x7a || opcode == 0x7c:
		err = integerShift(frame, opcode)
	case opcode == 0x79 || opcode == 0x7b || opcode == 0x7d:
		err = longShift(frame, opcode)
	case opcode == 0x84:
		err = incrementLocal(frame, uint16(instruction.Operands[0]), int32(int8(instruction.Operands[1])))
	case opcode == 0x85:
		err = convertIntToLong(frame)
	case opcode == 0x86:
		err = convertIntToFloat(frame)
	case opcode == 0x87:
		err = convertIntToDouble(frame)
	case opcode == 0x88:
		err = convertLongToInt(frame)
	case opcode == 0x89:
		err = convertLongToFloat(frame)
	case opcode == 0x8a:
		err = convertLongToDouble(frame)
	case opcode == 0x8b:
		err = convertFloatToInt(frame)
	case opcode == 0x8c:
		err = convertFloatToLong(frame)
	case opcode == 0x8d:
		err = convertFloatToDouble(frame)
	case opcode == 0x8e:
		err = convertDoubleToInt(frame)
	case opcode == 0x8f:
		err = convertDoubleToLong(frame)
	case opcode == 0x90:
		err = convertDoubleToFloat(frame)
	case opcode == 0x91 || opcode == 0x92 || opcode == 0x93:
		err = narrowInt(frame, opcode)
	case opcode == 0x94:
		err = compareLong(frame)
	case opcode == 0x95 || opcode == 0x96:
		err = compareFloat(frame, opcode)
	case opcode == 0x97 || opcode == 0x98:
		err = compareDouble(frame, opcode)
	case opcode >= 0x99 && opcode <= 0x9e:
		var branch bool
		branch, err = unaryIntegerCondition(frame, opcode)
		if err == nil && branch {
			nextPC, err = branchTarget(frame, instruction)
		}
	case opcode >= 0x9f && opcode <= 0xa4:
		var branch bool
		branch, err = binaryIntegerCondition(frame, opcode)
		if err == nil && branch {
			nextPC, err = branchTarget(frame, instruction)
		}
	case opcode == 0xa5 || opcode == 0xa6:
		var branch bool
		branch, err = referenceCondition(frame, opcode)
		if err == nil && branch {
			nextPC, err = branchTarget(frame, instruction)
		}
	case opcode == 0xa7:
		nextPC, err = branchTarget(frame, instruction)
	case opcode == 0xaa:
		nextPC, err = tableSwitchTarget(frame, instruction)
	case opcode == 0xab:
		nextPC, err = lookupSwitchTarget(frame, instruction)
	case opcode == 0xac:
		err = returnValue(frame, ValueInt)
	case opcode == 0xad:
		err = returnValue(frame, ValueLong)
	case opcode == 0xae:
		err = returnValue(frame, ValueFloat)
	case opcode == 0xaf:
		err = returnValue(frame, ValueDouble)
	case opcode == 0xb0:
		err = returnValue(frame, ValueReference)
	case opcode == 0xb1:
		frame.returned = true
	case opcode == 0xc6 || opcode == 0xc7:
		var branch bool
		branch, err = nullCondition(frame, opcode)
		if err == nil && branch {
			nextPC, err = branchTarget(frame, instruction)
		}
	case opcode == 0xc4:
		err = executeWide(frame, instruction)
	case opcode == 0xc2 || opcode == 0xc3:
		var monitor Reference
		monitor, err = popReference(frame)
		if err == nil && monitor == 0 {
			err = &JavaException{ClassName: "java/lang/NullPointerException", Message: "null monitor"}
		}
	default:
		return &UnsupportedOpcodeError{Owner: frame.Class.Name, Method: frame.Method.Name, PC: frame.pc, Opcode: instruction.Opcode, Mnemonic: instruction.Mnemonic}
	}
	if err != nil {
		return fail(err)
	}
	if !frame.returned {
		if uint64(nextPC) >= uint64(len(code)) {
			return fail(fmt.Errorf("program counter %d leaves method without return", nextPC))
		}
		frame.pc = nextPC
	}
	return nil
}

func executeWide(frame *Frame, instruction bytecode.Instruction) error {
	if len(instruction.Operands) < 3 {
		return fmt.Errorf("truncated wide instruction")
	}
	modified := instruction.Operands[0]
	index := uint16(instruction.Operands[1])<<8 | uint16(instruction.Operands[2])
	switch modified {
	case 0x15, 0x16, 0x17, 0x18, 0x19:
		return load(frame, index, loadKind(modified))
	case 0x36, 0x37, 0x38, 0x39, 0x3a:
		return store(frame, index, storeKind(modified))
	case 0x84:
		if len(instruction.Operands) != 5 {
			return fmt.Errorf("truncated wide iinc")
		}
		amount := int32(int16(uint16(instruction.Operands[3])<<8 | uint16(instruction.Operands[4])))
		return incrementLocal(frame, index, amount)
	default:
		return fmt.Errorf("unsupported wide opcode 0x%02x", modified)
	}
}

func load(frame *Frame, index uint16, kind ValueKind) error {
	value, err := frame.loadLocal(index, kind)
	if err != nil {
		return err
	}
	return frame.push(value)
}

func store(frame *Frame, index uint16, kind ValueKind) error {
	value, err := popKind(frame, kind)
	if err != nil {
		return err
	}
	return frame.storeLocal(index, value)
}

func loadKind(opcode byte) ValueKind {
	switch opcode {
	case 0x15:
		return ValueInt
	case 0x16:
		return ValueLong
	case 0x17:
		return ValueFloat
	case 0x18:
		return ValueDouble
	case 0x19:
		return ValueReference
	default:
		return ValueInvalid
	}
}

func storeKind(opcode byte) ValueKind {
	switch opcode {
	case 0x36:
		return ValueInt
	case 0x37:
		return ValueLong
	case 0x38:
		return ValueFloat
	case 0x39:
		return ValueDouble
	case 0x3a:
		return ValueReference
	default:
		return ValueInvalid
	}
}

func popKind(frame *Frame, kind ValueKind) (Value, error) {
	value, err := frame.pop()
	if err != nil {
		return Value{}, err
	}
	if value.kind != kind {
		return Value{}, fmt.Errorf("popped %s, want %s", value.kind, kind)
	}
	return value, nil
}

func popCategoryOne(frame *Frame) error {
	value, err := frame.pop()
	if err != nil {
		return err
	}
	if value.width() != 1 {
		return fmt.Errorf("pop cannot consume category-2 value")
	}
	return nil
}

func popTwoSlots(frame *Frame) error {
	first, err := frame.pop()
	if err != nil {
		return err
	}
	if first.width() == 2 {
		return nil
	}
	second, err := frame.pop()
	if err != nil {
		return err
	}
	if second.width() != 1 {
		return fmt.Errorf("pop2 has invalid category combination")
	}
	return nil
}

func duplicate(frame *Frame) error {
	value, err := frame.pop()
	if err != nil {
		return err
	}
	if value.width() != 1 {
		return fmt.Errorf("dup requires category-1 value")
	}
	if err := frame.push(value); err != nil {
		return err
	}
	return frame.push(value)
}

func duplicateX1(frame *Frame) error {
	first, err := frame.pop()
	if err != nil {
		return err
	}
	second, err := frame.pop()
	if err != nil || first.width() != 1 || second.width() != 1 {
		return fmt.Errorf("dup_x1 requires two category-1 values")
	}
	for _, value := range []Value{first, second, first} {
		if err := frame.push(value); err != nil {
			return err
		}
	}
	return nil
}

func duplicateX2(frame *Frame) error {
	first, err := frame.pop()
	if err != nil || first.width() != 1 {
		return fmt.Errorf("dup_x2 requires a category-1 top value")
	}
	second, err := frame.pop()
	if err != nil {
		return err
	}
	values := []Value{first, second, first}
	if second.width() == 1 {
		third, err := frame.pop()
		if err != nil || third.width() != 1 {
			return fmt.Errorf("dup_x2 has invalid category combination")
		}
		values = []Value{first, third, second, first}
	}
	for _, value := range values {
		if err := frame.push(value); err != nil {
			return err
		}
	}
	return nil
}

func duplicateTwo(frame *Frame) error {
	first, err := frame.pop()
	if err != nil {
		return err
	}
	if first.width() == 2 {
		if err := frame.push(first); err != nil {
			return err
		}
		return frame.push(first)
	}
	second, err := frame.pop()
	if err != nil || second.width() != 1 {
		return fmt.Errorf("dup2 requires one category-2 or two category-1 values")
	}
	for _, value := range []Value{second, first, second, first} {
		if err := frame.push(value); err != nil {
			return err
		}
	}
	return nil
}

func integerBinary(frame *Frame, opcode byte) error {
	right, err := popInt(frame)
	if err != nil {
		return err
	}
	left, err := popInt(frame)
	if err != nil {
		return err
	}
	var result int32
	switch opcode {
	case 0x60:
		result = left + right
	case 0x64:
		result = left - right
	case 0x68:
		result = left * right
	case 0x6c:
		if right == 0 {
			return fmt.Errorf("integer division by zero")
		}
		if left == math.MinInt32 && right == -1 {
			result = math.MinInt32
		} else {
			result = left / right
		}
	case 0x70:
		if right == 0 {
			return fmt.Errorf("integer remainder by zero")
		}
		result = left % right
	case 0x7e:
		result = left & right
	case 0x80:
		result = left | right
	case 0x82:
		result = left ^ right
	}
	return frame.push(IntValue(result))
}

func longBinary(frame *Frame, opcode byte) error {
	right, err := popLong(frame)
	if err != nil {
		return err
	}
	left, err := popLong(frame)
	if err != nil {
		return err
	}
	var result int64
	switch opcode {
	case 0x61:
		result = left + right
	case 0x65:
		result = left - right
	case 0x69:
		result = left * right
	case 0x6d:
		if right == 0 {
			return fmt.Errorf("long division by zero")
		}
		if left == math.MinInt64 && right == -1 {
			result = math.MinInt64
		} else {
			result = left / right
		}
	case 0x71:
		if right == 0 {
			return fmt.Errorf("long remainder by zero")
		}
		result = left % right
	case 0x7f:
		result = left & right
	case 0x81:
		result = left | right
	case 0x83:
		result = left ^ right
	}
	return frame.push(LongValue(result))
}

func floatBinary(frame *Frame, opcode byte) error {
	right, err := popFloat(frame)
	if err != nil {
		return err
	}
	left, err := popFloat(frame)
	if err != nil {
		return err
	}
	var result float32
	switch opcode {
	case 0x62:
		result = left + right
	case 0x66:
		result = left - right
	case 0x6a:
		result = left * right
	case 0x6e:
		result = left / right
	case 0x72:
		result = float32(math.Mod(float64(left), float64(right)))
	}
	return frame.push(FloatValue(result))
}

func doubleBinary(frame *Frame, opcode byte) error {
	right, err := popDouble(frame)
	if err != nil {
		return err
	}
	left, err := popDouble(frame)
	if err != nil {
		return err
	}
	var result float64
	switch opcode {
	case 0x63:
		result = left + right
	case 0x67:
		result = left - right
	case 0x6b:
		result = left * right
	case 0x6f:
		result = left / right
	case 0x73:
		result = math.Mod(left, right)
	}
	return frame.push(DoubleValue(result))
}

func integerUnary(frame *Frame, operation func(int32) int32) error {
	value, err := popInt(frame)
	if err != nil {
		return err
	}
	return frame.push(IntValue(operation(value)))
}

func longUnary(frame *Frame, operation func(int64) int64) error {
	value, err := popLong(frame)
	if err != nil {
		return err
	}
	return frame.push(LongValue(operation(value)))
}

func floatUnary(frame *Frame, operation func(float32) float32) error {
	value, err := popFloat(frame)
	if err != nil {
		return err
	}
	return frame.push(FloatValue(operation(value)))
}

func doubleUnary(frame *Frame, operation func(float64) float64) error {
	value, err := popDouble(frame)
	if err != nil {
		return err
	}
	return frame.push(DoubleValue(operation(value)))
}

func integerShift(frame *Frame, opcode byte) error {
	shift, err := popInt(frame)
	if err != nil {
		return err
	}
	value, err := popInt(frame)
	if err != nil {
		return err
	}
	amount := uint32(shift) & 0x1f
	var result int32
	switch opcode {
	case 0x78:
		result = value << amount
	case 0x7a:
		result = value >> amount
	case 0x7c:
		result = int32(uint32(value) >> amount)
	}
	return frame.push(IntValue(result))
}

func longShift(frame *Frame, opcode byte) error {
	shift, err := popInt(frame)
	if err != nil {
		return err
	}
	value, err := popLong(frame)
	if err != nil {
		return err
	}
	amount := uint32(shift) & 0x3f
	var result int64
	switch opcode {
	case 0x79:
		result = value << amount
	case 0x7b:
		result = value >> amount
	case 0x7d:
		result = int64(uint64(value) >> amount)
	}
	return frame.push(LongValue(result))
}

func incrementLocal(frame *Frame, index uint16, increment int32) error {
	value, err := frame.loadLocal(index, ValueInt)
	if err != nil {
		return err
	}
	return frame.storeLocal(index, IntValue(int32(value.raw)+increment))
}

func convertIntToLong(frame *Frame) error {
	value, err := popInt(frame)
	if err != nil {
		return err
	}
	return frame.push(LongValue(int64(value)))
}

func convertLongToInt(frame *Frame) error {
	value, err := popLong(frame)
	if err != nil {
		return err
	}
	return frame.push(IntValue(int32(value)))
}

func convertIntToFloat(frame *Frame) error {
	value, err := popInt(frame)
	if err != nil {
		return err
	}
	return frame.push(FloatValue(float32(value)))
}

func convertLongToFloat(frame *Frame) error {
	value, err := popLong(frame)
	if err != nil {
		return err
	}
	return frame.push(FloatValue(float32(value)))
}

func convertIntToDouble(frame *Frame) error {
	value, err := popInt(frame)
	if err != nil {
		return err
	}
	return frame.push(DoubleValue(float64(value)))
}

func convertLongToDouble(frame *Frame) error {
	value, err := popLong(frame)
	if err != nil {
		return err
	}
	return frame.push(DoubleValue(float64(value)))
}

func convertFloatToDouble(frame *Frame) error {
	value, err := popFloat(frame)
	if err != nil {
		return err
	}
	return frame.push(DoubleValue(float64(value)))
}

func convertFloatToInt(frame *Frame) error {
	value, err := popFloat(frame)
	if err != nil {
		return err
	}
	result := int32(0)
	switch {
	case math.IsNaN(float64(value)):
	case float64(value) >= float64(math.MaxInt32):
		result = math.MaxInt32
	case float64(value) <= float64(math.MinInt32):
		result = math.MinInt32
	default:
		result = int32(value)
	}
	return frame.push(IntValue(result))
}

func convertFloatToLong(frame *Frame) error {
	value, err := popFloat(frame)
	if err != nil {
		return err
	}
	result := int64(0)
	switch {
	case math.IsNaN(float64(value)):
	case float64(value) >= float64(math.MaxInt64):
		result = math.MaxInt64
	case float64(value) <= float64(math.MinInt64):
		result = math.MinInt64
	default:
		result = int64(value)
	}
	return frame.push(LongValue(result))
}

func convertDoubleToInt(frame *Frame) error {
	value, err := popDouble(frame)
	if err != nil {
		return err
	}
	result := int32(0)
	switch {
	case math.IsNaN(value):
	case value >= float64(math.MaxInt32):
		result = math.MaxInt32
	case value <= float64(math.MinInt32):
		result = math.MinInt32
	default:
		result = int32(value)
	}
	return frame.push(IntValue(result))
}

func convertDoubleToLong(frame *Frame) error {
	value, err := popDouble(frame)
	if err != nil {
		return err
	}
	result := int64(0)
	switch {
	case math.IsNaN(value):
	case value >= float64(math.MaxInt64):
		result = math.MaxInt64
	case value <= float64(math.MinInt64):
		result = math.MinInt64
	default:
		result = int64(value)
	}
	return frame.push(LongValue(result))
}

func convertDoubleToFloat(frame *Frame) error {
	value, err := popDouble(frame)
	if err != nil {
		return err
	}
	return frame.push(FloatValue(float32(value)))
}

func narrowInt(frame *Frame, opcode byte) error {
	value, err := popInt(frame)
	if err != nil {
		return err
	}
	switch opcode {
	case 0x91:
		value = int32(int8(value))
	case 0x92:
		value = int32(uint16(value))
	case 0x93:
		value = int32(int16(value))
	}
	return frame.push(IntValue(value))
}

func compareLong(frame *Frame) error {
	right, err := popLong(frame)
	if err != nil {
		return err
	}
	left, err := popLong(frame)
	if err != nil {
		return err
	}
	result := int32(0)
	if left < right {
		result = -1
	} else if left > right {
		result = 1
	}
	return frame.push(IntValue(result))
}

func compareFloat(frame *Frame, opcode byte) error {
	right, err := popFloat(frame)
	if err != nil {
		return err
	}
	left, err := popFloat(frame)
	if err != nil {
		return err
	}
	result := int32(0)
	if math.IsNaN(float64(left)) || math.IsNaN(float64(right)) {
		if opcode == 0x95 {
			result = -1
		} else {
			result = 1
		}
	} else if left < right {
		result = -1
	} else if left > right {
		result = 1
	}
	return frame.push(IntValue(result))
}

func compareDouble(frame *Frame, opcode byte) error {
	right, err := popDouble(frame)
	if err != nil {
		return err
	}
	left, err := popDouble(frame)
	if err != nil {
		return err
	}
	result := int32(0)
	if math.IsNaN(left) || math.IsNaN(right) {
		if opcode == 0x97 {
			result = -1
		} else {
			result = 1
		}
	} else if left < right {
		result = -1
	} else if left > right {
		result = 1
	}
	return frame.push(IntValue(result))
}

func unaryIntegerCondition(frame *Frame, opcode byte) (bool, error) {
	value, err := popInt(frame)
	if err != nil {
		return false, err
	}
	switch opcode {
	case 0x99:
		return value == 0, nil
	case 0x9a:
		return value != 0, nil
	case 0x9b:
		return value < 0, nil
	case 0x9c:
		return value >= 0, nil
	case 0x9d:
		return value > 0, nil
	default:
		return value <= 0, nil
	}
}

func binaryIntegerCondition(frame *Frame, opcode byte) (bool, error) {
	right, err := popInt(frame)
	if err != nil {
		return false, err
	}
	left, err := popInt(frame)
	if err != nil {
		return false, err
	}
	switch opcode {
	case 0x9f:
		return left == right, nil
	case 0xa0:
		return left != right, nil
	case 0xa1:
		return left < right, nil
	case 0xa2:
		return left >= right, nil
	case 0xa3:
		return left > right, nil
	default:
		return left <= right, nil
	}
}

func referenceCondition(frame *Frame, opcode byte) (bool, error) {
	right, err := popReference(frame)
	if err != nil {
		return false, err
	}
	left, err := popReference(frame)
	if err != nil {
		return false, err
	}
	if opcode == 0xa5 {
		return left == right, nil
	}
	return left != right, nil
}

func nullCondition(frame *Frame, opcode byte) (bool, error) {
	value, err := popReference(frame)
	if err != nil {
		return false, err
	}
	if opcode == 0xc6 {
		return value == 0, nil
	}
	return value != 0, nil
}

func branchTarget(frame *Frame, instruction bytecode.Instruction) (uint32, error) {
	offset := int64(readInt16(instruction.Operands))
	target := int64(instruction.Offset) + offset
	if target < 0 || target >= int64(len(frame.Method.Code.Bytecode)) {
		return 0, fmt.Errorf("branch target %d is outside method", target)
	}
	return uint32(target), nil
}

func tableSwitchTarget(frame *Frame, instruction bytecode.Instruction) (uint32, error) {
	key, err := popInt(frame)
	if err != nil {
		return 0, err
	}
	padding := int((4 - ((instruction.Offset + 1) % 4)) % 4)
	operands := instruction.Operands[padding:]
	selected := readInt32(operands[0:4])
	low := readInt32(operands[4:8])
	high := readInt32(operands[8:12])
	if key >= low && key <= high {
		entry := int(key-low) * 4
		selected = readInt32(operands[12+entry : 16+entry])
	}
	return switchTarget(frame, instruction.Offset, selected)
}

func lookupSwitchTarget(frame *Frame, instruction bytecode.Instruction) (uint32, error) {
	key, err := popInt(frame)
	if err != nil {
		return 0, err
	}
	padding := int((4 - ((instruction.Offset + 1) % 4)) % 4)
	operands := instruction.Operands[padding:]
	selected := readInt32(operands[0:4])
	pairs := readInt32(operands[4:8])
	for pair := int32(0); pair < pairs; pair++ {
		entry := 8 + int(pair)*8
		if readInt32(operands[entry:entry+4]) == key {
			selected = readInt32(operands[entry+4 : entry+8])
			break
		}
	}
	return switchTarget(frame, instruction.Offset, selected)
}

func switchTarget(frame *Frame, instructionOffset uint32, branchOffset int32) (uint32, error) {
	target := int64(instructionOffset) + int64(branchOffset)
	if target < 0 || target >= int64(len(frame.Method.Code.Bytecode)) {
		return 0, fmt.Errorf("switch target %d is outside method", target)
	}
	return uint32(target), nil
}

func returnValue(frame *Frame, kind ValueKind) error {
	value, err := popKind(frame, kind)
	if err != nil {
		return err
	}
	frame.result = value
	frame.hasResult = true
	frame.returned = true
	return nil
}

func popInt(frame *Frame) (int32, error) {
	value, err := popKind(frame, ValueInt)
	return int32(value.raw), err
}

func popLong(frame *Frame) (int64, error) {
	value, err := popKind(frame, ValueLong)
	return value.raw, err
}

func popFloat(frame *Frame) (float32, error) {
	value, err := popKind(frame, ValueFloat)
	if err != nil {
		return 0, err
	}
	return value.Float32()
}

func popDouble(frame *Frame) (float64, error) {
	value, err := popKind(frame, ValueDouble)
	if err != nil {
		return 0, err
	}
	return value.Float64()
}

func popReference(frame *Frame) (Reference, error) {
	value, err := popKind(frame, ValueReference)
	return Reference(value.raw), err
}

func readInt16(data []byte) int16 {
	return int16(uint16(data[0])<<8 | uint16(data[1]))
}

func readInt32(data []byte) int32 {
	return int32(uint32(data[0])<<24 | uint32(data[1])<<16 | uint32(data[2])<<8 | uint32(data[3]))
}

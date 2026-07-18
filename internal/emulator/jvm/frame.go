package jvm

import (
	"fmt"

	"github.com/j2me-revival/j2me-revival/internal/emulator/bytecode"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
)

type cachedInstruction struct {
	instruction bytecode.Instruction
	valid       bool
	invocation  cachedInvocation
}

type cachedInvocation struct {
	reference  classfile.MemberReference
	descriptor MethodDescriptor
	valid      bool
}

// Frame owns one method invocation's locals, operand stack, and program counter.
type Frame struct {
	Class  *classfile.Class
	Method *classfile.Member

	pc               uint32
	locals           []Value
	stack            []Value
	stackSlots       uint16
	returned         bool
	result           Value
	hasResult        bool
	initializesClass string
	decoded          []cachedInstruction
	callerPC         uint32
	callerPCValid    bool
}

// NewFrame creates a checked frame and places arguments in consecutive locals.
func NewFrame(class *classfile.Class, method *classfile.Member, arguments []Value) (*Frame, error) {
	if class == nil || class.Name == "" || method == nil || method.Code == nil {
		return nil, fmt.Errorf("declaring class and method with Code attribute are required")
	}
	frame := &Frame{Class: class, Method: method, locals: make([]Value, method.Code.MaxLocals), stack: make([]Value, 0, method.Code.MaxStack)}
	local := uint16(0)
	for _, argument := range arguments {
		if err := frame.storeLocal(local, argument); err != nil {
			return nil, fmt.Errorf("place argument at local %d: %w", local, err)
		}
		local += argument.width()
	}
	return frame, nil
}

func (f *Frame) ProgramCounter() uint32 { return f.pc }
func (f *Frame) Returned() bool         { return f.returned }

// ReturnValue returns a typed return value when the method did not return void.
func (f *Frame) ReturnValue() (Value, bool) { return f.result, f.hasResult }

func (f *Frame) push(value Value) error {
	if value.kind == ValueInvalid || value.kind == valueTop {
		return fmt.Errorf("cannot push %s value", value.kind)
	}
	if f.stackSlots+value.width() > f.Method.Code.MaxStack {
		return fmt.Errorf("operand stack overflow: need %d slots, maximum is %d", f.stackSlots+value.width(), f.Method.Code.MaxStack)
	}
	f.stack = append(f.stack, value)
	f.stackSlots += value.width()
	return nil
}

func (f *Frame) pop() (Value, error) {
	if len(f.stack) == 0 {
		return Value{}, fmt.Errorf("operand stack underflow")
	}
	last := len(f.stack) - 1
	value := f.stack[last]
	f.stack = f.stack[:last]
	f.stackSlots -= value.width()
	return value, nil
}

func (f *Frame) loadLocal(index uint16, kind ValueKind) (Value, error) {
	if int(index) >= len(f.locals) {
		return Value{}, fmt.Errorf("local index %d out of range", index)
	}
	value := f.locals[index]
	if value.kind != kind {
		return Value{}, fmt.Errorf("local %d contains %s, want %s", index, value.kind, kind)
	}
	if (kind == ValueLong || kind == ValueDouble) && (int(index)+1 >= len(f.locals) || f.locals[index+1].kind != valueTop) {
		return Value{}, fmt.Errorf("category-2 local %d has no second slot", index)
	}
	return value, nil
}

func (f *Frame) storeLocal(index uint16, value Value) error {
	if value.kind == ValueInvalid || value.kind == valueTop {
		return fmt.Errorf("cannot store %s value", value.kind)
	}
	if int(index)+int(value.width()) > len(f.locals) {
		return fmt.Errorf("local %d with width %d exceeds %d locals", index, value.width(), len(f.locals))
	}
	if (f.locals[index].kind == ValueLong || f.locals[index].kind == ValueDouble) && int(index)+1 < len(f.locals) {
		f.locals[index+1] = Value{}
	}
	if f.locals[index].kind == valueTop && index > 0 && (f.locals[index-1].kind == ValueLong || f.locals[index-1].kind == ValueDouble) {
		f.locals[index-1] = Value{}
	}
	f.locals[index] = value
	if value.kind == ValueLong || value.kind == ValueDouble {
		f.locals[index+1] = Value{kind: valueTop}
	}
	return nil
}

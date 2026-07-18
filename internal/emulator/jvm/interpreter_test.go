package jvm

import (
	"context"
	"errors"
	"testing"

	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
)

func TestInterpreterExecutesIntegerArithmetic(t *testing.T) {
	// bipush 7; iconst_5; imul; iconst_3; isub; ireturn
	frame := newTestFrame(t, []byte{0x10, 7, 0x08, 0x68, 0x06, 0x64, 0xac}, 2, 0)
	result, err := NewInterpreter().Execute(context.Background(), frame, 20)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	if result.Reason != StopReturned {
		t.Fatalf("stop reason = %v, want returned", result.Reason)
	}
	assertIntResult(t, frame, 32)
}

func TestInterpreterYieldsAndResumesLoop(t *testing.T) {
	// int i=0; while (i < 3) i++; return i
	code := []byte{
		0x03,       // 0: iconst_0
		0x3b,       // 1: istore_0
		0x1a,       // 2: iload_0
		0x10, 0x03, // 3: bipush 3
		0xa2, 0x00, 0x09, // 5: if_icmpge 14
		0x84, 0x00, 0x01, // 8: iinc 0, 1
		0xa7, 0xff, 0xf7, // 11: goto 2
		0x1a, // 14: iload_0
		0xac, // 15: ireturn
	}
	frame := newTestFrame(t, code, 2, 1)
	interpreter := NewInterpreter()
	first, err := interpreter.Execute(context.Background(), frame, 5)
	if err != nil {
		t.Fatalf("first Execute returned an error: %v", err)
	}
	if first.Reason != StopBudgetExhausted || frame.Returned() {
		t.Fatalf("first slice = %+v, returned=%v", first, frame.Returned())
	}
	second, err := interpreter.Execute(context.Background(), frame, 100)
	if err != nil {
		t.Fatalf("second Execute returned an error: %v", err)
	}
	if second.Reason != StopReturned {
		t.Fatalf("second stop reason = %v, want returned", second.Reason)
	}
	assertIntResult(t, frame, 3)
}

func TestInterpreterExecutesWideLocalsAndIncrement(t *testing.T) {
	code := []byte{
		0x04,                   // iconst_1
		0xc4, 0x36, 0x01, 0x00, // wide istore 256
		0xc4, 0x84, 0x01, 0x00, 1, 44, // wide iinc 256, 300
		0xc4, 0x15, 0x01, 0x00, // wide iload 256
		0xac, // ireturn
	}
	frame := newTestFrame(t, code, 2, 257)
	if _, err := NewInterpreter().Execute(context.Background(), frame, 20); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	assertIntResult(t, frame, 301)
}

func TestInterpreterExecutesCooperativeMonitors(t *testing.T) {
	// The cooperative JVM has no concurrent Java execution, so entering and
	// exiting a non-null monitor only consumes the corresponding references.
	code := []byte{0x2a, 0xc2, 0x2a, 0xc3, 0x04, 0xac}
	frame := newTestFrame(t, code, 1, 1)
	if err := frame.storeLocal(0, ReferenceValue(1)); err != nil {
		t.Fatal(err)
	}
	if _, err := NewInterpreter().Execute(context.Background(), frame, 20); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	assertIntResult(t, frame, 1)
}

func TestInterpreterHandlesLongCategoryTwoValues(t *testing.T) {
	frame := newTestFrame(t, []byte{0x0a, 0x0a, 0x61, 0xad}, 4, 0)
	_, err := NewInterpreter().Execute(context.Background(), frame, 10)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, ok := frame.ReturnValue()
	if !ok {
		t.Fatal("expected long return value")
	}
	got, err := value.Int64()
	if err != nil || got != 2 {
		t.Fatalf("return = %d, %v; want 2", got, err)
	}
}

func TestInterpreterExecutesFloatArithmetic(t *testing.T) {
	// 2.0f * 2.0f -> int 4
	frame := newTestFrame(t, []byte{0x0d, 0x0d, 0x6a, 0x8b, 0xac}, 2, 0)
	if _, err := NewInterpreter().Execute(context.Background(), frame, 10); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	assertIntResult(t, frame, 4)
}

func TestInterpreterExecutesDoubleArithmetic(t *testing.T) {
	// 1.0d + 1.0d -> int 2, exercising category-2 stack handling.
	frame := newTestFrame(t, []byte{0x0f, 0x0f, 0x63, 0x8e, 0xac}, 4, 0)
	if _, err := NewInterpreter().Execute(context.Background(), frame, 10); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	assertIntResult(t, frame, 2)
}

func TestInterpreterExecutesDupXInstructions(t *testing.T) {
	tests := []struct {
		name     string
		bytecode []byte
		want     int32
	}{
		{"dup_x1", []byte{0x04, 0x05, 0x5a, 0x60, 0x60, 0xac}, 5},
		{"dup_x2", []byte{0x04, 0x05, 0x06, 0x5b, 0x60, 0x60, 0x60, 0xac}, 9},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			frame := newTestFrame(t, test.bytecode, 4, 0)
			if _, err := NewInterpreter().Execute(context.Background(), frame, 20); err != nil {
				t.Fatal(err)
			}
			assertIntResult(t, frame, test.want)
		})
	}
}

func TestInterpreterBranchesOnNull(t *testing.T) {
	// null == null, so return 1.
	code := []byte{0x01, 0xc6, 0x00, 0x05, 0x03, 0xac, 0x04, 0xac}
	frame := newTestFrame(t, code, 1, 0)
	_, err := NewInterpreter().Execute(context.Background(), frame, 10)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	assertIntResult(t, frame, 1)
}

func TestInterpreterExecutesTableSwitch(t *testing.T) {
	code := []byte{
		0x04,       // 0: iconst_1
		0xaa, 0, 0, // 1: tableswitch padding
		0, 0, 0, 27, // default -> 28
		0, 0, 0, 0, // low
		0, 0, 0, 1, // high
		0, 0, 0, 23, // case 0 -> 24
		0, 0, 0, 25, // case 1 -> 26
		0x03, 0xac, // 24: return 0
		0x04, 0xac, // 26: return 1
		0x02, 0xac, // 28: return -1
	}
	frame := newTestFrame(t, code, 1, 0)
	if _, err := NewInterpreter().Execute(context.Background(), frame, 10); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	assertIntResult(t, frame, 1)
}

func TestInterpreterReportsUnsupportedOpcodePosition(t *testing.T) {
	frame := newTestFrame(t, []byte{0xbb, 0x00, 0x01, 0xb1}, 1, 0)
	_, err := NewInterpreter().Execute(context.Background(), frame, 10)
	var unsupported *UnsupportedOpcodeError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error = %v, want UnsupportedOpcodeError", err)
	}
	if unsupported.PC != 0 || unsupported.Opcode != 0xbb {
		t.Fatalf("unexpected unsupported opcode context: %+v", unsupported)
	}
}

func TestInterpreterRejectsOperandStackOverflow(t *testing.T) {
	frame := newTestFrame(t, []byte{0x04, 0xb1}, 0, 0)
	if _, err := NewInterpreter().Execute(context.Background(), frame, 10); err == nil {
		t.Fatal("expected operand stack overflow")
	}
}

func TestNewFramePlacesCategoryTwoArgument(t *testing.T) {
	method := &classfile.Member{Name: "argument", Descriptor: "(J)J", Code: &classfile.Code{MaxStack: 2, MaxLocals: 2, Bytecode: []byte{0x1e, 0xad}}}
	frame, err := NewFrame(&classfile.Class{Name: "Synthetic"}, method, []Value{LongValue(42)})
	if err != nil {
		t.Fatalf("NewFrame returned an error: %v", err)
	}
	if _, err := NewInterpreter().Execute(context.Background(), frame, 10); err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, ok := frame.ReturnValue()
	if !ok {
		t.Fatal("expected return value")
	}
	got, err := value.Int64()
	if err != nil || got != 42 {
		t.Fatalf("return = %d, %v; want 42", got, err)
	}
}

func newTestFrame(t *testing.T, code []byte, maxStack, maxLocals uint16) *Frame {
	t.Helper()
	method := &classfile.Member{Name: "test", Descriptor: "()I", Code: &classfile.Code{MaxStack: maxStack, MaxLocals: maxLocals, Bytecode: code}}
	frame, err := NewFrame(&classfile.Class{Name: "Synthetic"}, method, nil)
	if err != nil {
		t.Fatalf("NewFrame returned an error: %v", err)
	}
	return frame
}

func assertIntResult(t *testing.T, frame *Frame, want int32) {
	t.Helper()
	value, ok := frame.ReturnValue()
	if !ok {
		t.Fatal("expected return value")
	}
	got, err := value.Int32()
	if err != nil || got != want {
		t.Fatalf("return = %d, %v; want %d", got, err, want)
	}
}

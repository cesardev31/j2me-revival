package jvm

import (
	"context"
	"fmt"
	"testing"

	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
)

func TestMachineInvokesJavaMethod(t *testing.T) {
	class := &classfile.Class{Name: "A", Pool: methodPool("A", "addOne", "(I)I")}
	main := classfile.Member{Name: "main", Descriptor: "()I", Code: &classfile.Code{MaxStack: 1, Bytecode: []byte{0x05, 0xb8, 0x00, 0x06, 0xac}}}
	addOne := classfile.Member{Name: "addOne", Descriptor: "(I)I", Code: &classfile.Code{MaxStack: 2, MaxLocals: 1, Bytecode: []byte{0x1a, 0x04, 0x60, 0xac}}}
	class.Methods = []classfile.Member{main, addOne}
	machine := NewMachine(mapLoader{"A": class}, nil, nil)

	result, err := machine.Execute(context.Background(), class, &class.Methods[0], nil, 20)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, err := result.Value.Int32()
	if err != nil || value != 3 {
		t.Fatalf("result = %d, %v; want 3", value, err)
	}
}

func TestMachineReadsAndWritesInstanceField(t *testing.T) {
	class := &classfile.Class{Name: "A", Pool: fieldPool("A", "score", "I")}
	method := classfile.Member{Name: "field", Descriptor: "()I", Code: &classfile.Code{MaxStack: 2, MaxLocals: 1, Bytecode: []byte{
		0x2a, 0x08, 0xb5, 0x00, 0x06, // this.score = 5
		0x2a, 0xb4, 0x00, 0x06, 0xac, // return this.score
	}}}
	class.Methods = []classfile.Member{method}
	machine := NewMachine(mapLoader{"A": class}, nil, nil)
	receiver, _ := machine.Heap.AllocateObject("A")

	result, err := machine.Execute(context.Background(), class, &class.Methods[0], []Value{ReferenceValue(receiver)}, 20)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, err := result.Value.Int32()
	if err != nil || value != 5 {
		t.Fatalf("result = %d, %v; want 5", value, err)
	}
}

func TestMachineAllocatesAndUsesPrimitiveArray(t *testing.T) {
	class := &classfile.Class{Name: "A"}
	method := classfile.Member{Name: "array", Descriptor: "()I", Code: &classfile.Code{MaxStack: 3, MaxLocals: 1, Bytecode: []byte{
		0x06, 0xbc, 0x0a, 0x4b, // int[] values = new int[3]
		0x2a, 0x04, 0x10, 0x07, 0x4f, // values[1] = 7
		0x2a, 0x04, 0x2e, 0xac, // return values[1]
	}}}
	class.Methods = []classfile.Member{method}
	machine := NewMachine(mapLoader{"A": class}, nil, nil)

	result, err := machine.Execute(context.Background(), class, &class.Methods[0], nil, 30)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, err := result.Value.Int32()
	if err != nil || value != 7 {
		t.Fatalf("result = %d, %v; want 7", value, err)
	}
}

func TestMachineInitializesClassBeforeStaticRead(t *testing.T) {
	class := &classfile.Class{Name: "A", Pool: fieldPool("A", "value", "I")}
	initializer := classfile.Member{Name: "<clinit>", Descriptor: "()V", Code: &classfile.Code{MaxStack: 1, Bytecode: []byte{0x10, 0x07, 0xb3, 0x00, 0x06, 0xb1}}}
	main := classfile.Member{Name: "main", Descriptor: "()I", Code: &classfile.Code{MaxStack: 1, Bytecode: []byte{0xb2, 0x00, 0x06, 0xac}}}
	class.Methods = []classfile.Member{initializer, main}
	machine := NewMachine(mapLoader{"A": class}, nil, nil)

	result, err := machine.Execute(context.Background(), class, &class.Methods[1], nil, 30)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, err := result.Value.Int32()
	if err != nil || value != 7 {
		t.Fatalf("result = %d, %v; want initialized value 7", value, err)
	}
}

func TestMachineDispatchesNativeJavaExceptionToHandler(t *testing.T) {
	pool := methodPool("A", "fail", "()I")
	pool = append(pool,
		classfile.Constant{Tag: classfile.ConstantUTF8, Text: "java/lang/Exception"},
		classfile.Constant{Tag: classfile.ConstantClass, First: 7},
	)
	class := &classfile.Class{Name: "A", Pool: pool}
	method := classfile.Member{Name: "main", Descriptor: "()I", Code: &classfile.Code{
		MaxStack:   1,
		Bytecode:   []byte{0xb8, 0x00, 0x06, 0x57, 0x10, 0x07, 0xac},
		Exceptions: []classfile.ExceptionHandler{{StartPC: 0, EndPC: 3, HandlerPC: 3, CatchType: 8}},
	}}
	class.Methods = []classfile.Member{method}
	registry := NewNativeRegistry()
	if err := registry.Register(MethodKey{"A", "fail", "()I"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, &JavaException{ClassName: "java/lang/NumberFormatException", Message: "synthetic"}
	}); err != nil {
		t.Fatal(err)
	}
	machine := NewMachine(mapLoader{"A": class}, nil, registry)
	result, err := machine.Execute(context.Background(), class, &class.Methods[0], nil, 20)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, err := result.Value.Int32()
	if err != nil || value != 7 {
		t.Fatalf("result = %d, %v; want handler result 7", value, err)
	}
}

func TestCLDCNativesReturnMIDletPropertyBytes(t *testing.T) {
	heap := NewHeap()
	registry := NewCLDCNatives(map[string]string{"MIDlet-Version": "1.0.2"})
	machine := NewMachine(mapLoader{}, heap, registry)
	receiver, _ := heap.AllocateObject("GloftDIRU")
	key := heap.AllocateString("MIDlet-Version")
	propertyNative, _ := registry.lookup(MethodKey{"javax/microedition/midlet/MIDlet", "getAppProperty", "(Ljava/lang/String;)Ljava/lang/String;"})
	property, err := propertyNative(context.Background(), machine, receiver, []Value{ReferenceValue(key)})
	if err != nil {
		t.Fatalf("getAppProperty returned an error: %v", err)
	}
	stringRef, _ := property.Value.Reference()
	bytesNative, _ := registry.lookup(MethodKey{"java/lang/String", "getBytes", "()[B"})
	bytesResult, err := bytesNative(context.Background(), machine, stringRef, nil)
	if err != nil {
		t.Fatalf("String.getBytes returned an error: %v", err)
	}
	bytesRef, _ := bytesResult.Value.Reference()
	got, err := heap.ByteArray(bytesRef)
	if err != nil || string(got) != "1.0.2" {
		t.Fatalf("bytes = %q, %v; want 1.0.2", got, err)
	}
}

type mapLoader map[string]*classfile.Class

func (l mapLoader) Load(_ context.Context, name string) (*classfile.Class, error) {
	class := l[name]
	if class == nil {
		return nil, fmt.Errorf("class %s not found", name)
	}
	return class, nil
}

func methodPool(owner, name, descriptor string) classfile.ConstantPool {
	return classfile.ConstantPool{{},
		{Tag: classfile.ConstantUTF8, Text: owner},
		{Tag: classfile.ConstantClass, First: 1},
		{Tag: classfile.ConstantUTF8, Text: name},
		{Tag: classfile.ConstantUTF8, Text: descriptor},
		{Tag: classfile.ConstantNameAndType, First: 3, Second: 4},
		{Tag: classfile.ConstantMethodRef, First: 2, Second: 5},
	}
}

func fieldPool(owner, name, descriptor string) classfile.ConstantPool {
	pool := methodPool(owner, name, descriptor)
	pool[6].Tag = classfile.ConstantFieldRef
	return pool
}

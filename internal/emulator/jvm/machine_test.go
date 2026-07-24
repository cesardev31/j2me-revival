package jvm

import (
	"context"
	"fmt"
	"testing"
	"time"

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

func TestMachineGarbageCollectionIncludesAllRuntimeRoots(t *testing.T) {
	class := &classfile.Class{
		Name: "Worker",
		Methods: []classfile.Member{{
			Name: "run", Descriptor: "()V",
			Code: &classfile.Code{MaxLocals: 1, Bytecode: []byte{0xb1}},
		}},
	}
	heap := NewHeap()
	staticRoot, _ := heap.AllocateObject("Static")
	runnableRoot, _ := heap.AllocateObject("Worker")
	frameRoot, _ := heap.AllocateObject("Worker")
	garbage, _ := heap.AllocateObject("Garbage")
	machine := NewMachine(mapLoader{"Worker": class}, heap, nil)
	machine.statics[FieldKey{Owner: "Worker", Name: "root", Descriptor: "Ljava/lang/Object;"}] = ReferenceValue(staticRoot)
	if err := machine.EnqueueRunnable(runnableRoot); err != nil {
		t.Fatal(err)
	}
	execution, err := machine.Start(context.Background(), class, &class.Methods[0], []Value{ReferenceValue(frameRoot)})
	if err != nil {
		t.Fatal(err)
	}
	heap.allocationsSinceCollection = collectionAllocationInterval
	stats := machine.CollectGarbage(nil, execution)
	if stats.Collected != 1 {
		t.Fatalf("collected %d objects, want 1", stats.Collected)
	}
	for _, reference := range []Reference{staticRoot, runnableRoot, frameRoot} {
		if _, err := heap.ClassName(reference); err != nil {
			t.Fatalf("runtime root %d was collected: %v", reference, err)
		}
	}
	if _, err := heap.ClassName(garbage); err == nil {
		t.Fatal("unreachable object survived runtime collection")
	}
}

func TestMachineDispatchesInheritedObjectEquals(t *testing.T) {
	class := &classfile.Class{
		Name: "A", SuperName: "java/lang/Object", Pool: methodPool("A", "equals", "(Ljava/lang/Object;)Z"),
		Methods: []classfile.Member{{
			Name: "same", Descriptor: "(Ljava/lang/Object;)Z",
			Code: &classfile.Code{MaxStack: 2, MaxLocals: 2, Bytecode: []byte{0x2a, 0x2b, 0xb6, 0x00, 0x06, 0xac}},
		}},
	}
	heap := NewHeap()
	receiver, _ := heap.AllocateObject("A")
	other, _ := heap.AllocateObject("A")
	machine := NewMachine(mapLoader{"A": class}, heap, NewCLDCNatives(nil))
	for _, test := range []struct {
		argument Reference
		want     int32
	}{{receiver, 1}, {other, 0}} {
		result, err := machine.Execute(context.Background(), class, &class.Methods[0], []Value{ReferenceValue(receiver), ReferenceValue(test.argument)}, 20)
		if err != nil {
			t.Fatal(err)
		}
		got, _ := result.Value.Int32()
		if got != test.want {
			t.Fatalf("equals(%d) = %d, want %d", test.argument, got, test.want)
		}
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

func TestMachineResolvesInheritedFieldToDeclaringClass(t *testing.T) {
	descriptor := "Ljava/lang/Object;"
	base := &classfile.Class{
		Name:   "Base",
		Pool:   fieldPool("Base", "value", descriptor),
		Fields: []classfile.Member{{Name: "value", Descriptor: descriptor}},
		Methods: []classfile.Member{{
			Name: "set", Descriptor: "(Ljava/lang/Object;)V",
			Code: &classfile.Code{MaxStack: 2, MaxLocals: 2, Bytecode: []byte{0x2a, 0x2b, 0xb5, 0x00, 0x06, 0xb1}},
		}},
	}
	sub := &classfile.Class{
		Name: "Sub", SuperName: "Base", Pool: fieldPool("Sub", "value", descriptor),
		Methods: []classfile.Member{{
			Name: "get", Descriptor: "()Ljava/lang/Object;",
			Code: &classfile.Code{MaxStack: 1, MaxLocals: 1, Bytecode: []byte{0x2a, 0xb4, 0x00, 0x06, 0xb0}},
		}},
	}
	heap := NewHeap()
	receiver, _ := heap.AllocateObject("Sub")
	want, _ := heap.AllocateObject("java/lang/Object")
	machine := NewMachine(mapLoader{"Base": base, "Sub": sub}, heap, NewCLDCNatives(nil))
	if _, err := machine.Execute(context.Background(), base, &base.Methods[0], []Value{ReferenceValue(receiver), ReferenceValue(want)}, 20); err != nil {
		t.Fatal(err)
	}
	result, err := machine.Execute(context.Background(), sub, &sub.Methods[0], []Value{ReferenceValue(receiver)}, 20)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := result.Value.Reference()
	if got != want {
		t.Fatalf("inherited field value = %d, want %d", got, want)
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

func TestMachineAllocatesMultidimensionalArray(t *testing.T) {
	pool := classfile.ConstantPool{{},
		{Tag: classfile.ConstantUTF8, Text: "[[I"},
		{Tag: classfile.ConstantClass, First: 1},
	}
	class := &classfile.Class{Name: "A", Pool: pool}
	method := classfile.Member{Name: "array", Descriptor: "()I", Code: &classfile.Code{MaxStack: 2, Bytecode: []byte{
		0x05, 0x06, 0xc5, 0x00, 0x02, 0x02, // int[2][3]
		0x03, 0x32, 0xbe, 0xac, // return array[0].length
	}}}
	class.Methods = []classfile.Member{method}
	machine := NewMachine(mapLoader{"A": class}, nil, nil)

	result, err := machine.Execute(context.Background(), class, &class.Methods[0], nil, 30)
	if err != nil {
		t.Fatalf("Execute returned an error: %v", err)
	}
	value, err := result.Value.Int32()
	if err != nil || value != 3 {
		t.Fatalf("inner array length = %d, %v; want 3", value, err)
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

func TestMachineExecutionResumesCallStackAfterBudget(t *testing.T) {
	class := &classfile.Class{Name: "A"}
	method := classfile.Member{Name: "value", Descriptor: "()I", Code: &classfile.Code{MaxStack: 1, Bytecode: []byte{0x10, 0x2a, 0xac}}}
	class.Methods = []classfile.Member{method}
	machine := NewMachine(mapLoader{"A": class}, nil, nil)
	execution, err := machine.Start(context.Background(), class, &class.Methods[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := execution.Run(context.Background(), 2)
	if err != nil || first.Reason != StopBudgetExhausted {
		t.Fatalf("first slice = %+v, pc=%d, %v", first, execution.frames[len(execution.frames)-1].pc, err)
	}
	second, err := execution.Run(context.Background(), 1)
	if err != nil || second.Reason != StopReturned {
		t.Fatalf("second slice = %+v, pc=%d, %v", second, execution.frames[len(execution.frames)-1].pc, err)
	}
	value, err := second.Value.Int32()
	if err != nil || value != 42 {
		t.Fatalf("resumed value = %d, %v", value, err)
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

func TestMachineUnwindsJavaExceptionToCallerHandler(t *testing.T) {
	pool := classfile.ConstantPool{{},
		{Tag: classfile.ConstantUTF8, Text: "A"},                              // 1
		{Tag: classfile.ConstantClass, First: 1},                              // 2
		{Tag: classfile.ConstantUTF8, Text: "fail"},                           // 3
		{Tag: classfile.ConstantUTF8, Text: "()V"},                            // 4
		{Tag: classfile.ConstantNameAndType, First: 3, Second: 4},             // 5
		{Tag: classfile.ConstantMethodRef, First: 2, Second: 5},               // 6
		{Tag: classfile.ConstantUTF8, Text: "java/lang/Object"},               // 7
		{Tag: classfile.ConstantClass, First: 7},                              // 8
		{Tag: classfile.ConstantUTF8, Text: "hashCode"},                       // 9
		{Tag: classfile.ConstantUTF8, Text: "()I"},                            // 10
		{Tag: classfile.ConstantNameAndType, First: 9, Second: 10},            // 11
		{Tag: classfile.ConstantMethodRef, First: 8, Second: 11},              // 12
		{Tag: classfile.ConstantUTF8, Text: "java/lang/NullPointerException"}, // 13
		{Tag: classfile.ConstantClass, First: 13},                             // 14
	}
	class := &classfile.Class{Name: "A", SuperName: "java/lang/Object", Pool: pool}
	main := classfile.Member{
		Name: "main", Descriptor: "()I",
		Code: &classfile.Code{MaxStack: 1, Bytecode: []byte{0xb8, 0x00, 0x06, 0x03, 0xac, 0x57, 0x04, 0xac}, Exceptions: []classfile.ExceptionHandler{{StartPC: 0, EndPC: 3, HandlerPC: 5, CatchType: 14}}},
	}
	fail := classfile.Member{Name: "fail", Descriptor: "()V", Code: &classfile.Code{MaxStack: 1, Bytecode: []byte{0x01, 0xb6, 0x00, 0x0c, 0x57, 0xb1}}}
	class.Methods = []classfile.Member{main, fail}
	machine := NewMachine(mapLoader{"A": class}, NewHeap(), NewCLDCNatives(nil))
	result, err := machine.Execute(context.Background(), class, &class.Methods[0], nil, 30)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := result.Value.Int32()
	if got != 1 {
		t.Fatalf("caller catch returned %d, want 1", got)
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

func TestCLDCNativesReturnNullForMissingMIDletProperty(t *testing.T) {
	heap := NewHeap()
	registry := NewCLDCNatives(nil)
	machine := NewMachine(mapLoader{}, heap, registry)
	receiver, _ := heap.AllocateObject("Game")
	key := heap.AllocateString("ms-multiLang")
	propertyNative, _ := registry.lookup(MethodKey{"javax/microedition/midlet/MIDlet", "getAppProperty", "(Ljava/lang/String;)Ljava/lang/String;"})
	property, err := propertyNative(context.Background(), machine, receiver, []Value{ReferenceValue(key)})
	if err != nil {
		t.Fatalf("getAppProperty returned an error: %v", err)
	}
	reference, _ := property.Value.Reference()
	if reference != 0 {
		t.Fatalf("missing property returned reference %d, want null", reference)
	}
}

func TestCLDCNativesRegisterMIDPBaseConstructors(t *testing.T) {
	registry := NewCLDCNatives(nil)
	for _, owner := range []string{
		"javax/microedition/lcdui/Displayable",
		"javax/microedition/lcdui/Canvas",
		"javax/microedition/lcdui/game/GameCanvas",
	} {
		constructor, found := registry.lookup(MethodKey{owner, "<init>", "()V"})
		if !found || constructor == nil {
			t.Fatalf("missing no-op constructor for %s", owner)
		}
	}
}

func TestCanvasGetGameActionMapsDirectionalAndFireKeys(t *testing.T) {
	registry := NewCLDCNatives(nil)
	getGameAction, found := registry.lookup(MethodKey{"javax/microedition/lcdui/Canvas", "getGameAction", "(I)I"})
	if !found {
		t.Fatal("Canvas.getGameAction was not registered")
	}
	for keyCode, expected := range map[int32]int32{-1: 1, -3: 2, -4: 5, -2: 6, -5: 8, '2': 1, '5': 8, -6: 0} {
		result, err := getGameAction(context.Background(), nil, 0, []Value{IntValue(keyCode)})
		if err != nil {
			t.Fatalf("getGameAction(%d): %v", keyCode, err)
		}
		action, _ := result.Value.Int32()
		if action != expected {
			t.Fatalf("getGameAction(%d) = %d, want %d", keyCode, action, expected)
		}
	}
}

func TestCanvasDimensionsFollowDisplayProfile(t *testing.T) {
	registry := NewCLDCNativesWithDisplay(nil, fixedClock{}, 640, 360)
	for descriptor, expected := range map[string]int32{"getWidth": 640, "getHeight": 360} {
		method, found := registry.lookup(MethodKey{"javax/microedition/lcdui/Canvas", descriptor, "()I"})
		if !found {
			t.Fatalf("Canvas.%s was not registered", descriptor)
		}
		result, err := method(context.Background(), nil, 0, nil)
		if err != nil {
			t.Fatalf("Canvas.%s: %v", descriptor, err)
		}
		got, _ := result.Value.Int32()
		if got != expected {
			t.Fatalf("Canvas.%s = %d, want %d", descriptor, got, expected)
		}
	}
}

func TestThrowablePrintStackTraceResolvesThroughHostExceptionHierarchy(t *testing.T) {
	machine := NewMachine(mapLoader{}, NewHeap(), NewCLDCNatives(nil))
	method, found, err := machine.resolveVirtualNative(
		context.Background(),
		"java/lang/IllegalArgumentException",
		"printStackTrace",
		"()V",
	)
	if err != nil || !found || method == nil {
		t.Fatalf("resolve printStackTrace = %v, %v, %v", method, found, err)
	}
	if _, err := method(context.Background(), machine, 1, nil); err != nil {
		t.Fatalf("printStackTrace: %v", err)
	}
}

func TestHashtableMatchesDistinctIntegerKeysByValue(t *testing.T) {
	heap := NewHeap()
	registry := NewCLDCNatives(nil)
	machine := NewMachine(mapLoader{}, heap, registry)
	table, _ := heap.AllocateObject("java/util/Hashtable")
	firstKey, _ := heap.AllocateObject("java/lang/Integer")
	secondKey, _ := heap.AllocateObject("java/lang/Integer")
	value, _ := heap.AllocateObject("java/lang/Object")
	integerField := FieldKey{Owner: "java/lang/Integer", Name: "value", Descriptor: "I"}
	_ = heap.PutField(firstKey, integerField, IntValue(42))
	_ = heap.PutField(secondKey, integerField, IntValue(42))
	constructor, _ := registry.lookup(MethodKey{"java/util/Hashtable", "<init>", "()V"})
	put, _ := registry.lookup(MethodKey{"java/util/Hashtable", "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"})
	get, _ := registry.lookup(MethodKey{"java/util/Hashtable", "get", "(Ljava/lang/Object;)Ljava/lang/Object;"})
	if _, err := constructor(context.Background(), machine, table, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := put(context.Background(), machine, table, []Value{ReferenceValue(firstKey), ReferenceValue(value)}); err != nil {
		t.Fatal(err)
	}
	result, err := get(context.Background(), machine, table, []Value{ReferenceValue(secondKey)})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := result.Value.Reference()
	if got != value {
		t.Fatalf("Hashtable.get returned %d; want %d", got, value)
	}
}

func TestIntegerValueOfStringCreatesBoxedInteger(t *testing.T) {
	heap := NewHeap()
	registry := NewCLDCNatives(nil)
	machine := NewMachine(nil, heap, registry)
	valueOf, found := registry.lookup(MethodKey{"java/lang/Integer", "valueOf", "(Ljava/lang/String;)Ljava/lang/Integer;"})
	if !found {
		t.Fatal("Integer.valueOf(String) was not registered")
	}
	text := heap.AllocateString("42")
	result, err := valueOf(context.Background(), machine, 0, []Value{ReferenceValue(text)})
	if err != nil {
		t.Fatal(err)
	}
	reference, _ := result.Value.Reference()
	value, found, err := heap.GetField(reference, FieldKey{Owner: "java/lang/Integer", Name: "value", Descriptor: "I"})
	if err != nil || !found {
		t.Fatalf("boxed value missing: found=%v err=%v", found, err)
	}
	integer, _ := value.Int32()
	if integer != 42 {
		t.Fatalf("boxed value = %d, want 42", integer)
	}
}

func TestIntegerToStringFormatsSignedDecimal(t *testing.T) {
	heap := NewHeap()
	registry := NewCLDCNatives(nil)
	machine := NewMachine(nil, heap, registry)
	toString, found := registry.lookup(MethodKey{"java/lang/Integer", "toString", "(I)Ljava/lang/String;"})
	if !found {
		t.Fatal("Integer.toString(int) was not registered")
	}
	result, err := toString(context.Background(), machine, 0, []Value{IntValue(-42)})
	if err != nil {
		t.Fatal(err)
	}
	reference, _ := result.Value.Reference()
	formatted, err := heap.String(reference)
	if err != nil {
		t.Fatal(err)
	}
	if formatted != "-42" {
		t.Fatalf("Integer.toString(-42) = %q", formatted)
	}
}

func TestRandomSetSeedRestartsDeterministicSequence(t *testing.T) {
	heap := NewHeap()
	registry := NewCLDCNatives(nil)
	machine := NewMachine(nil, heap, registry)
	reference, _ := heap.AllocateObject("java/util/Random")
	constructor, _ := registry.lookup(MethodKey{"java/util/Random", "<init>", "(J)V"})
	setSeed, _ := registry.lookup(MethodKey{"java/util/Random", "setSeed", "(J)V"})
	nextInt, _ := registry.lookup(MethodKey{"java/util/Random", "nextInt", "()I"})
	if _, err := constructor(context.Background(), machine, reference, []Value{LongValue(123)}); err != nil {
		t.Fatal(err)
	}
	first, err := nextInt(context.Background(), machine, reference, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := setSeed(context.Background(), machine, reference, []Value{LongValue(123)}); err != nil {
		t.Fatal(err)
	}
	restarted, err := nextInt(context.Background(), machine, reference, nil)
	if err != nil {
		t.Fatal(err)
	}
	if first.Value.raw != restarted.Value.raw {
		t.Fatalf("sequence did not restart: %d != %d", first.Value.raw, restarted.Value.raw)
	}
}

func TestMachineYieldsSleepingExecutionWithoutBlocking(t *testing.T) {
	method := &classfile.Member{
		Name:       "run",
		Descriptor: "()V",
		Code: &classfile.Code{MaxStack: 2, Bytecode: []byte{
			0x0a,             // lconst_1
			0xb8, 0x00, 0x06, // invokestatic Thread.sleep:(J)V
			0xb1, // return
		}},
	}
	class := &classfile.Class{Name: "Sleeper", Pool: methodPool("java/lang/Thread", "sleep", "(J)V"), Methods: []classfile.Member{*method}}
	machine := NewMachine(mapLoader{"Sleeper": class}, NewHeap(), NewCLDCNatives(nil))
	execution, err := machine.Start(context.Background(), class, &class.Methods[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	first, err := execution.Run(context.Background(), 10)
	if err != nil {
		t.Fatal(err)
	}
	if first.Reason != StopSleeping || first.Sleep != time.Millisecond {
		t.Fatalf("first run = reason %v sleep %s", first.Reason, first.Sleep)
	}
	second, err := execution.Run(context.Background(), 10)
	if err != nil || second.Reason != StopReturned {
		t.Fatalf("resume = reason %v err %v", second.Reason, err)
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

package jvm

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
)

// Clock isolates host timing from deterministic JVM tests.
type Clock interface {
	NowMillis() int64
	Sleep(context.Context, time.Duration) error
}

type fixedClock struct{}

func (fixedClock) NowMillis() int64                           { return 0 }
func (fixedClock) Sleep(context.Context, time.Duration) error { return nil }

// MethodKey uniquely identifies a JVM method.
type MethodKey struct {
	ClassName  string
	Name       string
	Descriptor string
}

// NativeResult represents either a void return or one typed JVM value.
type NativeResult struct {
	Value    Value
	HasValue bool
}

// NativeMethod implements a deliberate host boundary. Receiver is zero for
// static methods and arguments excludes the receiver.
type NativeMethod func(context.Context, *Machine, Reference, []Value) (NativeResult, error)

// NativeRegistry is an injected, thread-safe method table with no global state.
type NativeRegistry struct {
	mu      sync.RWMutex
	methods map[MethodKey]NativeMethod
}

func NewNativeRegistry() *NativeRegistry {
	return &NativeRegistry{methods: make(map[MethodKey]NativeMethod)}
}

func (r *NativeRegistry) Register(key MethodKey, method NativeMethod) error {
	if key.ClassName == "" || key.Name == "" || key.Descriptor == "" || method == nil {
		return fmt.Errorf("complete native method registration is required")
	}
	if _, err := ParseMethodDescriptor(key.Descriptor); err != nil {
		return fmt.Errorf("register %s.%s: %w", key.ClassName, key.Name, err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.methods[key]; exists {
		return fmt.Errorf("native method already registered: %s.%s%s", key.ClassName, key.Name, key.Descriptor)
	}
	r.methods[key] = method
	return nil
}

func (r *NativeRegistry) lookup(key MethodKey) (NativeMethod, bool) {
	if r == nil {
		return nil, false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	method, ok := r.methods[key]
	return method, ok
}

// Supports reports whether a host method can be linked by the runtime. Normal
// virtual methods walk the emulated host hierarchy; constructors must exist on
// the referenced class because invokespecial does not inherit them.
func (r *NativeRegistry) Supports(key MethodKey) bool {
	if key.Name == "<init>" {
		_, found := r.lookup(key)
		return found
	}
	for current := key.ClassName; current != ""; current = hostSuperclass(current) {
		if _, found := r.lookup(MethodKey{ClassName: current, Name: key.Name, Descriptor: key.Descriptor}); found {
			return true
		}
	}
	return false
}

// NewCLDCNatives returns the minimal host library needed by the first MIDlet
// constructor path. More Java ME APIs are registered by their own modules.
func NewCLDCNatives(properties map[string]string) *NativeRegistry {
	return NewCLDCNativesWithClock(properties, fixedClock{})
}

// NewCLDCNativesWithClock creates the host library with explicit time semantics.
func NewCLDCNativesWithClock(properties map[string]string, clock Clock) *NativeRegistry {
	return NewCLDCNativesWithDisplay(properties, clock, 240, 320)
}

// NewCLDCNativesWithDisplay creates the host library for a concrete Java ME
// display profile. Canvas dimensions must match the framebuffer owned by the
// host so games can lay out and clip their graphics correctly.
func NewCLDCNativesWithDisplay(properties map[string]string, clock Clock, displayWidth, displayHeight int) *NativeRegistry {
	if clock == nil {
		clock = fixedClock{}
	}
	if displayWidth <= 0 || displayHeight <= 0 {
		displayWidth, displayHeight = 240, 320
	}
	registry := NewNativeRegistry()
	register := func(key MethodKey, method NativeMethod) {
		registry.methods[key] = method
	}
	noOpConstructor := func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	}
	register(MethodKey{"java/lang/Object", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"java/lang/Throwable", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"java/lang/Throwable", "printStackTrace", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		// CLDC devices commonly omit a writable stderr stream. Applications use
		// printStackTrace for diagnostics inside catch blocks, so it must not
		// become a second failure while handling the original exception.
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Object", "equals", "(Ljava/lang/Object;)Z"}, func(_ context.Context, _ *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		other, _ := arguments[0].Reference()
		result := int32(0)
		if receiver == other {
			result = 1
		}
		return NativeResult{Value: IntValue(result), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Object", "hashCode", "()I"}, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(int32(uint32(receiver) ^ uint32(uint64(receiver)>>32))), HasValue: true}, nil
	})
	register(MethodKey{"java/io/PrintStream", "println", "(Ljava/lang/String;)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"java/io/PrintStream", "println", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"com/nokia/mid/ui/DeviceControl", "setLights", "(II)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		// Desktop hosts do not expose the phone keypad/backlight. Treat the
		// request as successfully applied so Nokia-targeted games keep running.
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Object", "getClass", "()Ljava/lang/Class;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		className, err := machine.Heap.ClassName(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateClassObject(className)), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Object", "wait", "(J)V"}, func(ctx context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		milliseconds, _ := arguments[0].Int64()
		if milliseconds < 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "negative wait duration"}
		}
		return NativeResult{}, &SleepRequest{Duration: time.Duration(milliseconds) * time.Millisecond}
	})
	register(MethodKey{"java/lang/Object", "wait", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		// A truly indefinite monitor wait requires preemptible Java threads. In
		// the cooperative scheduler this acts as a yield point.
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Object", "notify", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Object", "notifyAll", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	registerStringBufferNatives(register)
	registerHashtableNatives(register)
	registerRandomNatives(register)
	registerVectorNatives(register)
	register(MethodKey{"java/lang/String", "<init>", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.InitializeString(receiver, "")
	})
	register(MethodKey{"java/lang/String", "<init>", "(Ljava/lang/String;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		source, _ := arguments[0].Reference()
		if source == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "source String is null"}
		}
		text, err := machine.Heap.String(source)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeString(receiver, text)
	})
	register(MethodKey{"java/lang/String", "<init>", "([BIILjava/lang/String;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		bytesReference, _ := arguments[0].Reference()
		contents, err := machine.Heap.ByteArray(bytesReference)
		if err != nil {
			return NativeResult{}, err
		}
		offset, _ := arguments[1].Int32()
		length, _ := arguments[2].Int32()
		charsetReference, _ := arguments[3].Reference()
		charset, err := machine.Heap.String(charsetReference)
		if err != nil {
			return NativeResult{}, err
		}
		if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(len(contents)) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IndexOutOfBoundsException", Message: "invalid String byte range"}
		}
		text, err := decodeStringBytes(contents[offset:offset+length], charset)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeString(receiver, text)
	})
	register(MethodKey{"java/lang/String", "<init>", "([BLjava/lang/String;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		bytesReference, _ := arguments[0].Reference()
		contents, err := machine.Heap.ByteArray(bytesReference)
		if err != nil {
			return NativeResult{}, err
		}
		charsetReference, _ := arguments[1].Reference()
		charset, err := machine.Heap.String(charsetReference)
		if err != nil {
			return NativeResult{}, err
		}
		text, err := decodeStringBytes(contents, charset)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeString(receiver, text)
	})
	register(MethodKey{"java/lang/String", "<init>", "([BII)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		bytesReference, _ := arguments[0].Reference()
		contents, err := machine.Heap.ByteArray(bytesReference)
		if err != nil {
			return NativeResult{}, err
		}
		offset, _ := arguments[1].Int32()
		length, _ := arguments[2].Int32()
		if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(len(contents)) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "invalid String byte range"}
		}
		text, err := decodeStringBytes(contents[offset:offset+length], "ISO-8859-1")
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeString(receiver, text)
	})
	register(MethodKey{"java/lang/String", "<init>", "([B)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		bytesReference, _ := arguments[0].Reference()
		contents, err := machine.Heap.ByteArray(bytesReference)
		if err != nil {
			return NativeResult{}, err
		}
		text, err := decodeStringBytes(contents, "ISO-8859-1")
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeString(receiver, text)
	})
	registerStringNatives(register)
	registerFontNatives(register)
	integerValue := FieldKey{Owner: "java/lang/Integer", Name: "value", Descriptor: "I"}
	register(MethodKey{"java/lang/Integer", "<init>", "(I)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.PutField(receiver, integerValue, arguments[0])
	})
	shortValue := FieldKey{Owner: "java/lang/Short", Name: "value", Descriptor: "S"}
	register(MethodKey{"java/lang/Short", "<init>", "(S)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.PutField(receiver, shortValue, arguments[0])
	})
	register(MethodKey{"java/lang/Integer", "intValue", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		value, found, err := machine.Heap.GetField(receiver, integerValue)
		if err != nil {
			return NativeResult{}, err
		}
		if !found {
			value = IntValue(0)
		}
		return NativeResult{Value: value, HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Integer", "byteValue", "()B"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		value, found, err := machine.Heap.GetField(receiver, integerValue)
		if err != nil {
			return NativeResult{}, err
		}
		if !found {
			value = IntValue(0)
		}
		return NativeResult{Value: IntValue(int32(int8(value.raw))), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Integer", "parseInt", "(Ljava/lang/String;)I"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		reference, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		if reference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NumberFormatException", Message: "null"}
		}
		text, err := machine.Heap.String(reference)
		if err != nil {
			return NativeResult{}, err
		}
		parsed, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NumberFormatException", Message: text}
		}
		return NativeResult{Value: IntValue(int32(parsed)), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Integer", "toString", "(I)Ljava/lang/String;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(strconv.FormatInt(int64(value), 10))), HasValue: true}, nil
	})
	allocateInteger := func(machine *Machine, value int32) (NativeResult, error) {
		reference, err := machine.Heap.AllocateObject("java/lang/Integer")
		if err != nil {
			return NativeResult{}, err
		}
		if err := machine.Heap.PutField(reference, integerValue, IntValue(value)); err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(reference), HasValue: true}, nil
	}
	register(MethodKey{"java/lang/Integer", "valueOf", "(I)Ljava/lang/Integer;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		return allocateInteger(machine, value)
	})
	register(MethodKey{"java/lang/Integer", "valueOf", "(Ljava/lang/String;)Ljava/lang/Integer;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		reference, _ := arguments[0].Reference()
		if reference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NumberFormatException", Message: "null"}
		}
		text, err := machine.Heap.String(reference)
		if err != nil {
			return NativeResult{}, err
		}
		parsed, err := strconv.ParseInt(text, 10, 32)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NumberFormatException", Message: text}
		}
		return allocateInteger(machine, int32(parsed))
	})
	threadTarget := FieldKey{Owner: "java/lang/Thread", Name: "target", Descriptor: "Ljava/lang/Runnable;"}
	register(MethodKey{"java/lang/Thread", "<init>", "(Ljava/lang/Runnable;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.PutField(receiver, threadTarget, arguments[0])
	})
	register(MethodKey{"java/lang/Thread", "start", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		target, found, err := machine.Heap.GetField(receiver, threadTarget)
		if err != nil {
			return NativeResult{}, err
		}
		if !found {
			return NativeResult{}, fmt.Errorf("Thread has no Runnable target")
		}
		reference, err := target.Reference()
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.EnqueueRunnable(reference)
	})
	register(MethodKey{"java/lang/Thread", "currentThread", "()Ljava/lang/Thread;"}, func(_ context.Context, machine *Machine, _ Reference, _ []Value) (NativeResult, error) {
		thread, err := machine.Heap.AllocateObject("java/lang/Thread")
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(thread), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Thread", "setPriority", "(I)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Thread", "yield", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Thread", "sleep", "(J)V"}, func(ctx context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		milliseconds, _ := arguments[0].Int64()
		if milliseconds < 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "negative sleep duration"}
		}
		return NativeResult{}, &SleepRequest{Duration: time.Duration(milliseconds) * time.Millisecond}
	})
	register(MethodKey{"javax/microedition/midlet/MIDlet", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/midlet/MIDlet", "notifyDestroyed", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"javax/microedition/midlet/MIDlet", "notifyPaused", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"javax/microedition/midlet/MIDlet", "platformRequest", "(Ljava/lang/String;)Z"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		// External URL/application launching is deliberately denied until a host
		// permission broker exists. MIDP reports this as false, not as failure.
		return NativeResult{Value: IntValue(0), HasValue: true}, nil
	})
	// MIDP UI classes are host-provided. Their Java constructors have no
	// state to initialize in the compatibility layer, but application classes
	// still invoke them with invokespecial during construction.
	register(MethodKey{"javax/microedition/lcdui/Displayable", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/Canvas", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "<init>", "(Z)V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "getKeyCode", "(I)I"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		return NativeResult{Value: arguments[0], HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Canvas", "getGameAction", "(I)I"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		keyCode, _ := arguments[0].Int32()
		// MIDP Canvas action constants: UP=1, LEFT=2, RIGHT=5,
		// DOWN=6 and FIRE=8. Numeric keypad aliases match common Nokia
		// devices targeted by these games.
		action := int32(0)
		switch keyCode {
		case -1, '2':
			action = 1
		case -3, '4':
			action = 2
		case -4, '6':
			action = 5
		case -2, '8':
			action = 6
		case -5, '5':
			action = 8
		}
		return NativeResult{Value: IntValue(action), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Canvas", "setFullScreenMode", "(Z)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	for _, callback := range []string{"keyPressed", "keyReleased", "keyRepeated"} {
		register(MethodKey{"javax/microedition/lcdui/Canvas", callback, "(I)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
			// Canvas callbacks are override points. The application implementation
			// wins during virtual dispatch; this is the MIDP default fallback.
			return NativeResult{}, nil
		})
	}
	register(MethodKey{"javax/microedition/lcdui/Canvas", "getWidth", "()I"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(int32(displayWidth)), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Canvas", "getHeight", "()I"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(int32(displayHeight)), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Display", "getDisplay", "(Ljavax/microedition/midlet/MIDlet;)Ljavax/microedition/lcdui/Display;"}, func(_ context.Context, machine *Machine, _ Reference, _ []Value) (NativeResult, error) {
		display, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Display")
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(display), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Display", "setCurrent", "(Ljavax/microedition/lcdui/Displayable;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		key := FieldKey{Owner: "javax/microedition/lcdui/Display", Name: "current", Descriptor: "Ljavax/microedition/lcdui/Displayable;"}
		return NativeResult{}, machine.Heap.PutField(receiver, key, arguments[0])
	})
	register(MethodKey{"javax/microedition/lcdui/Display", "getCurrent", "()Ljavax/microedition/lcdui/Displayable;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		key := FieldKey{Owner: "javax/microedition/lcdui/Display", Name: "current", Descriptor: "Ljavax/microedition/lcdui/Displayable;"}
		current, found, err := machine.Heap.GetField(receiver, key)
		if err != nil {
			return NativeResult{}, err
		}
		if !found {
			current = ReferenceValue(0)
		}
		return NativeResult{Value: current, HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Display", "vibrate", "(I)Z"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(0), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/System", "currentTimeMillis", "()J"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{Value: LongValue(clock.NowMillis()), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/System", "gc", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/System", "arraycopy", "(Ljava/lang/Object;ILjava/lang/Object;II)V"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		source, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		sourcePosition, _ := arguments[1].Int32()
		destination, err := arguments[2].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		destinationPosition, _ := arguments[3].Int32()
		length, _ := arguments[4].Int32()
		return NativeResult{}, machine.Heap.ArrayCopy(source, sourcePosition, destination, destinationPosition, length)
	})
	register(MethodKey{"java/lang/Math", "abs", "(I)I"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		if value < 0 {
			value = -value
		}
		return NativeResult{Value: IntValue(value), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Math", "abs", "(J)J"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int64()
		if value < 0 {
			value = -value
		}
		return NativeResult{Value: LongValue(value), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Math", "abs", "(F)F"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Float32()
		return NativeResult{Value: FloatValue(float32(math.Abs(float64(value)))), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/Math", "abs", "(D)D"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Float64()
		return NativeResult{Value: DoubleValue(math.Abs(value)), HasValue: true}, nil
	})
	for name, operation := range map[string]func(float64) float64{
		"cos":  math.Cos,
		"sin":  math.Sin,
		"sqrt": math.Sqrt,
	} {
		register(MethodKey{"java/lang/Math", name, "(D)D"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
			value, _ := arguments[0].Float64()
			return NativeResult{Value: DoubleValue(operation(value)), HasValue: true}, nil
		})
	}
	for name, operation := range map[string]func(int32, int32) int32{
		"min": func(left, right int32) int32 {
			if left < right {
				return left
			}
			return right
		},
		"max": func(left, right int32) int32 {
			if left > right {
				return left
			}
			return right
		},
	} {
		register(MethodKey{"java/lang/Math", name, "(II)I"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
			left, _ := arguments[0].Int32()
			right, _ := arguments[1].Int32()
			return NativeResult{Value: IntValue(operation(left, right)), HasValue: true}, nil
		})
	}
	for name, operation := range map[string]func(int64, int64) int64{
		"min": func(left, right int64) int64 {
			if left < right {
				return left
			}
			return right
		},
		"max": func(left, right int64) int64 {
			if left > right {
				return left
			}
			return right
		},
	} {
		register(MethodKey{"java/lang/Math", name, "(JJ)J"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
			left, _ := arguments[0].Int64()
			right, _ := arguments[1].Int64()
			return NativeResult{Value: LongValue(operation(left, right)), HasValue: true}, nil
		})
	}
	for name, operation := range map[string]func(float32, float32) float32{
		"min": func(left, right float32) float32 { return float32(math.Min(float64(left), float64(right))) },
		"max": func(left, right float32) float32 { return float32(math.Max(float64(left), float64(right))) },
	} {
		register(MethodKey{"java/lang/Math", name, "(FF)F"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
			left, _ := arguments[0].Float32()
			right, _ := arguments[1].Float32()
			return NativeResult{Value: FloatValue(operation(left, right)), HasValue: true}, nil
		})
	}
	for name, operation := range map[string]func(float64, float64) float64{
		"min": math.Min,
		"max": math.Max,
	} {
		register(MethodKey{"java/lang/Math", name, "(DD)D"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
			left, _ := arguments[0].Float64()
			right, _ := arguments[1].Float64()
			return NativeResult{Value: DoubleValue(operation(left, right)), HasValue: true}, nil
		})
	}

	propertyCopy := make(map[string]string, len(properties))
	for key, value := range properties {
		propertyCopy[key] = value
	}
	systemProperties := map[string]string{
		"microedition.platform":      "J2ME Revival Linux",
		"microedition.configuration": "CLDC-1.1",
		"microedition.profiles":      "MIDP-2.0",
		"microedition.locale":        "en-US",
		"user.language":              "en",
		"user.country":               "US",
		"file.separator":             "/",
		"line.separator":             "\n",
	}
	for key, value := range propertyCopy {
		systemProperties[key] = value
	}
	register(MethodKey{"java/lang/System", "getProperty", "(Ljava/lang/String;)Ljava/lang/String;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		keyReference, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		key, err := machine.Heap.String(keyReference)
		if err != nil {
			return NativeResult{}, err
		}
		value, found := systemProperties[key]
		if !found {
			return NativeResult{Value: ReferenceValue(0), HasValue: true}, nil
		}
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(value)), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/midlet/MIDlet", "getAppProperty", "(Ljava/lang/String;)Ljava/lang/String;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		keyRef, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		key, err := machine.Heap.String(keyRef)
		if err != nil {
			return NativeResult{}, err
		}
		value, found := propertyCopy[key]
		if !found {
			// MIDP specifies null for an absent application property. Returning an
			// empty string changes feature-selection branches in real games (for
			// example, it can turn a missing resource name into the JAR root).
			return NativeResult{Value: ReferenceValue(0), HasValue: true}, nil
		}
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(value)), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/String", "getBytes", "()[B"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		value, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateByteArray([]byte(value))), HasValue: true}, nil
	})
	return registry
}

func registerHashtableNatives(register func(MethodKey, NativeMethod)) {
	register(MethodKey{"java/util/Hashtable", "<init>", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.InitializeHashtable(receiver)
	})
	register(MethodKey{"java/util/Hashtable", "get", "(Ljava/lang/Object;)Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		key, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		value, err := machine.Heap.HashtableGet(receiver, key)
		return NativeResult{Value: ReferenceValue(value), HasValue: true}, err
	})
	register(MethodKey{"java/util/Hashtable", "put", "(Ljava/lang/Object;Ljava/lang/Object;)Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		key, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		value, err := arguments[1].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		previous, err := machine.Heap.HashtablePut(receiver, key, value)
		return NativeResult{Value: ReferenceValue(previous), HasValue: true}, err
	})
	register(MethodKey{"java/util/Hashtable", "remove", "(Ljava/lang/Object;)Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		key, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		previous, err := machine.Heap.HashtableRemove(receiver, key)
		return NativeResult{Value: ReferenceValue(previous), HasValue: true}, err
	})
}

func registerRandomNatives(register func(MethodKey, NativeMethod)) {
	register(MethodKey{"java/util/Random", "<init>", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.InitializeRandom(receiver, 1)
	})
	register(MethodKey{"java/util/Random", "<init>", "(J)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		seed, err := arguments[0].Int64()
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeRandom(receiver, seed)
	})
	register(MethodKey{"java/util/Random", "setSeed", "(J)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		seed, err := arguments[0].Int64()
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, machine.Heap.InitializeRandom(receiver, seed)
	})
	register(MethodKey{"java/util/Random", "nextInt", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		value, err := machine.Heap.RandomNextInt(receiver)
		return NativeResult{Value: IntValue(value), HasValue: true}, err
	})
	register(MethodKey{"java/util/Random", "nextInt", "(I)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		bound, err := arguments[0].Int32()
		if err != nil {
			return NativeResult{}, err
		}
		value, err := machine.Heap.RandomNextIntBounded(receiver, bound)
		return NativeResult{Value: IntValue(value), HasValue: true}, err
	})
}

func registerVectorNatives(register func(MethodKey, NativeMethod)) {
	enumerationVector := FieldKey{Owner: "java/util/Enumeration", Name: "vector", Descriptor: "Ljava/util/Vector;"}
	enumerationIndex := FieldKey{Owner: "java/util/Enumeration", Name: "index", Descriptor: "I"}
	register(MethodKey{"java/util/Vector", "<init>", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.InitializeVector(receiver, 10)
	})
	register(MethodKey{"java/util/Vector", "<init>", "(I)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		capacity, _ := arguments[0].Int32()
		return NativeResult{}, machine.Heap.InitializeVector(receiver, capacity)
	})
	register(MethodKey{"java/util/Vector", "<init>", "(II)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		capacity, _ := arguments[0].Int32()
		return NativeResult{}, machine.Heap.InitializeVector(receiver, capacity)
	})
	register(MethodKey{"java/util/Vector", "size", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		size, err := machine.Heap.VectorSize(receiver)
		return NativeResult{Value: IntValue(size), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "isEmpty", "()Z"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		size, err := machine.Heap.VectorSize(receiver)
		return NativeResult{Value: IntValue(boolInt(size == 0)), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "contains", "(Ljava/lang/Object;)Z"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Reference()
		contains, err := machine.Heap.VectorContains(receiver, value)
		return NativeResult{Value: IntValue(boolInt(contains)), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "indexOf", "(Ljava/lang/Object;)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Reference()
		index, err := machine.Heap.VectorIndexOf(receiver, value)
		return NativeResult{Value: IntValue(index), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "copyInto", "([Ljava/lang/Object;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		destination, _ := arguments[0].Reference()
		if destination == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "destination is null"}
		}
		values, err := machine.Heap.VectorSnapshot(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		length, err := machine.Heap.ArrayLength(destination)
		if err != nil {
			return NativeResult{}, err
		}
		if int(length) < len(values) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "destination is too small"}
		}
		for index, value := range values {
			if err := machine.Heap.ArrayStore(destination, int32(index), ReferenceValue(value)); err != nil {
				return NativeResult{}, err
			}
		}
		return NativeResult{}, nil
	})
	register(MethodKey{"java/util/Vector", "elements", "()Ljava/util/Enumeration;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		enumeration, err := machine.Heap.AllocateObject("java/util/Enumeration")
		if err != nil {
			return NativeResult{}, err
		}
		if err := machine.Heap.PutField(enumeration, enumerationVector, ReferenceValue(receiver)); err != nil {
			return NativeResult{}, err
		}
		if err := machine.Heap.PutField(enumeration, enumerationIndex, IntValue(0)); err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(enumeration), HasValue: true}, nil
	})
	enumerationState := func(machine *Machine, receiver Reference) (Reference, int32, error) {
		vectorValue, found, err := machine.Heap.GetField(receiver, enumerationVector)
		if err != nil || !found {
			return 0, 0, fmt.Errorf("Enumeration %d is not initialized", receiver)
		}
		indexValue, found, err := machine.Heap.GetField(receiver, enumerationIndex)
		if err != nil || !found {
			return 0, 0, fmt.Errorf("Enumeration %d has no index", receiver)
		}
		vector, _ := vectorValue.Reference()
		index, _ := indexValue.Int32()
		return vector, index, nil
	}
	register(MethodKey{"java/util/Enumeration", "hasMoreElements", "()Z"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		vector, index, err := enumerationState(machine, receiver)
		if err != nil {
			return NativeResult{}, err
		}
		size, err := machine.Heap.VectorSize(vector)
		return NativeResult{Value: IntValue(boolInt(index < size)), HasValue: true}, err
	})
	register(MethodKey{"java/util/Enumeration", "nextElement", "()Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		vector, index, err := enumerationState(machine, receiver)
		if err != nil {
			return NativeResult{}, err
		}
		size, err := machine.Heap.VectorSize(vector)
		if err != nil {
			return NativeResult{}, err
		}
		if index >= size {
			return NativeResult{}, &JavaException{ClassName: "java/util/NoSuchElementException", Message: "Enumeration exhausted"}
		}
		value, err := machine.Heap.VectorElementAt(vector, index)
		if err != nil {
			return NativeResult{}, err
		}
		if err := machine.Heap.PutField(receiver, enumerationIndex, IntValue(index+1)); err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(value), HasValue: true}, nil
	})
	register(MethodKey{"java/util/Vector", "elementAt", "(I)Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		index, _ := arguments[0].Int32()
		value, err := machine.Heap.VectorElementAt(receiver, index)
		return NativeResult{Value: ReferenceValue(value), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "firstElement", "()Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		value, err := machine.Heap.VectorElementAt(receiver, 0)
		return NativeResult{Value: ReferenceValue(value), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "lastElement", "()Ljava/lang/Object;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		size, err := machine.Heap.VectorSize(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		value, err := machine.Heap.VectorElementAt(receiver, size-1)
		return NativeResult{Value: ReferenceValue(value), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "addElement", "(Ljava/lang/Object;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Reference()
		_, err := machine.Heap.VectorAdd(receiver, value)
		return NativeResult{}, err
	})
	register(MethodKey{"java/util/Vector", "insertElementAt", "(Ljava/lang/Object;I)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Reference()
		index, _ := arguments[1].Int32()
		return NativeResult{}, machine.Heap.VectorInsert(receiver, value, index)
	})
	register(MethodKey{"java/util/Vector", "removeElementAt", "(I)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		index, _ := arguments[0].Int32()
		_, err := machine.Heap.VectorRemoveElementAt(receiver, index)
		return NativeResult{}, err
	})
	register(MethodKey{"java/util/Vector", "removeElement", "(Ljava/lang/Object;)Z"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Reference()
		removed, err := machine.Heap.VectorRemoveElement(receiver, value)
		return NativeResult{Value: IntValue(boolInt(removed)), HasValue: true}, err
	})
	register(MethodKey{"java/util/Vector", "removeAllElements", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.VectorRemoveAll(receiver)
	})
	register(MethodKey{"java/util/Vector", "setElementAt", "(Ljava/lang/Object;I)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Reference()
		index, _ := arguments[1].Int32()
		return NativeResult{}, machine.Heap.VectorSetElementAt(receiver, value, index)
	})
}

func decodeStringBytes(contents []byte, charset string) (string, error) {
	switch strings.ToUpper(strings.ReplaceAll(charset, "_", "-")) {
	case "UTF-8", "UTF8":
		return string(contents), nil
	case "ISO-8859-1", "ISO8859-1", "LATIN1":
		runes := make([]rune, len(contents))
		for index, value := range contents {
			runes[index] = rune(value)
		}
		return string(runes), nil
	case "US-ASCII", "ASCII":
		result := make([]byte, len(contents))
		for index, value := range contents {
			if value > 0x7f {
				result[index] = '?'
			} else {
				result[index] = value
			}
		}
		return string(result), nil
	default:
		return "", &JavaException{ClassName: "java/io/UnsupportedEncodingException", Message: charset}
	}
}

func registerStringNatives(register func(MethodKey, NativeMethod)) {
	units := func(text string) []uint16 { return utf16.Encode([]rune(text)) }
	register(MethodKey{"java/lang/String", "toCharArray", "()[C"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		encoded := units(text)
		array, err := machine.Heap.AllocateArray("C", int32(len(encoded)))
		if err != nil {
			return NativeResult{}, err
		}
		for index, character := range encoded {
			if err := machine.Heap.ArrayStore(array, int32(index), IntValue(int32(character))); err != nil {
				return NativeResult{}, err
			}
		}
		return NativeResult{Value: ReferenceValue(array), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/String", "length", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		return NativeResult{Value: IntValue(int32(len(units(text)))), HasValue: err == nil}, err
	})
	register(MethodKey{"java/lang/String", "charAt", "(I)C"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		index, _ := arguments[0].Int32()
		encoded := units(text)
		if index < 0 || int(index) >= len(encoded) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "char index outside String"}
		}
		return NativeResult{Value: IntValue(int32(encoded[index])), HasValue: true}, nil
	})
	indexOf := func(machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		character, _ := arguments[0].Int32()
		from := int32(0)
		if len(arguments) > 1 {
			from, _ = arguments[1].Int32()
		}
		if from < 0 {
			from = 0
		}
		position := int32(-1)
		encoded := units(text)
		for index := int(from); index < len(encoded); index++ {
			if int32(encoded[index]) == character {
				position = int32(index)
				break
			}
		}
		return NativeResult{Value: IntValue(position), HasValue: true}, nil
	}
	register(MethodKey{"java/lang/String", "indexOf", "(I)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return indexOf(machine, receiver, arguments)
	})
	register(MethodKey{"java/lang/String", "indexOf", "(II)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return indexOf(machine, receiver, arguments)
	})
	indexOfString := func(machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		needleReference, err := arguments[0].Reference()
		if err != nil || needleReference == 0 {
			return NativeResult{Value: IntValue(-1), HasValue: true}, nil
		}
		needle, err := machine.Heap.String(needleReference)
		if err != nil {
			return NativeResult{}, err
		}
		start := int32(0)
		if len(arguments) > 1 {
			start, _ = arguments[1].Int32()
			if start < 0 {
				start = 0
			}
		}
		textUnits := units(text)
		needleUnits := units(needle)
		if len(needleUnits) == 0 {
			if int(start) > len(textUnits) {
				return NativeResult{Value: IntValue(int32(len(textUnits))), HasValue: true}, nil
			}
			return NativeResult{Value: IntValue(start), HasValue: true}, nil
		}
		for index := int(start); index+len(needleUnits) <= len(textUnits); index++ {
			found := true
			for offset := range needleUnits {
				if textUnits[index+offset] != needleUnits[offset] {
					found = false
					break
				}
			}
			if found {
				return NativeResult{Value: IntValue(int32(index)), HasValue: true}, nil
			}
		}
		return NativeResult{Value: IntValue(-1), HasValue: true}, nil
	}
	register(MethodKey{"java/lang/String", "indexOf", "(Ljava/lang/String;)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return indexOfString(machine, receiver, arguments)
	})
	register(MethodKey{"java/lang/String", "indexOf", "(Ljava/lang/String;I)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return indexOfString(machine, receiver, arguments)
	})
	register(MethodKey{"java/lang/String", "substring", "(II)Ljava/lang/String;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		start, _ := arguments[0].Int32()
		end, _ := arguments[1].Int32()
		encoded := units(text)
		if start < 0 || end < start || int(end) > len(encoded) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "invalid substring range"}
		}
		value := utf16.Decode(encoded[start:end])
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(string(value))), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/String", "substring", "(I)Ljava/lang/String;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		start, _ := arguments[0].Int32()
		encoded := units(text)
		if start < 0 || int(start) > len(encoded) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "invalid substring start"}
		}
		value := utf16.Decode(encoded[start:])
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(string(value))), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/String", "endsWith", "(Ljava/lang/String;)Z"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		suffixReference, _ := arguments[0].Reference()
		suffix, err := machine.Heap.String(suffixReference)
		return NativeResult{Value: IntValue(boolInt(strings.HasSuffix(text, suffix))), HasValue: err == nil}, err
	})
	register(MethodKey{"java/lang/String", "startsWith", "(Ljava/lang/String;)Z"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		prefixReference, _ := arguments[0].Reference()
		prefix, err := machine.Heap.String(prefixReference)
		return NativeResult{Value: IntValue(boolInt(strings.HasPrefix(text, prefix))), HasValue: err == nil}, err
	})
	register(MethodKey{"java/lang/String", "equals", "(Ljava/lang/Object;)Z"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		other, _ := arguments[0].Reference()
		if other == 0 {
			return NativeResult{Value: IntValue(0), HasValue: true}, nil
		}
		otherText, err := machine.Heap.String(other)
		if err != nil {
			return NativeResult{Value: IntValue(0), HasValue: true}, nil
		}
		return NativeResult{Value: IntValue(boolInt(text == otherText)), HasValue: true}, nil
	})
	for name, transform := range map[string]func(string) string{
		"toLowerCase": strings.ToLower,
		"toUpperCase": strings.ToUpper,
		"trim": func(value string) string {
			return strings.TrimFunc(value, func(character rune) bool { return character <= 0x20 })
		},
	} {
		register(MethodKey{"java/lang/String", name, "()Ljava/lang/String;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			text, err := machine.Heap.String(receiver)
			if err != nil {
				return NativeResult{}, err
			}
			return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(transform(text))), HasValue: true}, nil
		})
	}
	register(MethodKey{"java/lang/String", "compareTo", "(Ljava/lang/String;)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		left, err := machine.Heap.String(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		rightReference, _ := arguments[0].Reference()
		right, err := machine.Heap.String(rightReference)
		if err != nil {
			return NativeResult{}, err
		}
		comparison := int32(strings.Compare(left, right))
		return NativeResult{Value: IntValue(comparison), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/String", "valueOf", "(I)Ljava/lang/String;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(strconv.FormatInt(int64(value), 10))), HasValue: true}, nil
	})
}

func boolInt(value bool) int32 {
	if value {
		return 1
	}
	return 0
}

func registerFontNatives(register func(MethodKey, NativeMethod)) {
	faceKey := FieldKey{Owner: "javax/microedition/lcdui/Font", Name: "face", Descriptor: "I"}
	styleKey := FieldKey{Owner: "javax/microedition/lcdui/Font", Name: "style", Descriptor: "I"}
	sizeKey := FieldKey{Owner: "javax/microedition/lcdui/Font", Name: "size", Descriptor: "I"}
	create := func(machine *Machine, face, style, size int32) (Reference, error) {
		font, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Font")
		if err != nil {
			return 0, err
		}
		for key, value := range map[FieldKey]int32{faceKey: face, styleKey: style, sizeKey: size} {
			if err := machine.Heap.PutField(font, key, IntValue(value)); err != nil {
				return 0, err
			}
		}
		return font, nil
	}
	register(MethodKey{"javax/microedition/lcdui/Font", "getFont", "(III)Ljavax/microedition/lcdui/Font;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		face, _ := arguments[0].Int32()
		style, _ := arguments[1].Int32()
		size, _ := arguments[2].Int32()
		font, err := create(machine, face, style, size)
		return NativeResult{Value: ReferenceValue(font), HasValue: err == nil}, err
	})
	register(MethodKey{"javax/microedition/lcdui/Font", "getDefaultFont", "()Ljavax/microedition/lcdui/Font;"}, func(_ context.Context, machine *Machine, _ Reference, _ []Value) (NativeResult, error) {
		font, err := create(machine, 0, 0, 0)
		return NativeResult{Value: ReferenceValue(font), HasValue: err == nil}, err
	})
	fontMetric := func(machine *Machine, receiver Reference, key FieldKey) int32 {
		value, found, err := machine.Heap.GetField(receiver, key)
		if err != nil || !found {
			return 0
		}
		result, _ := value.Int32()
		return result
	}
	height := func(machine *Machine, receiver Reference) int32 {
		switch fontMetric(machine, receiver, sizeKey) {
		case 8: // SIZE_SMALL
			return 11
		case 16: // SIZE_LARGE
			return 18
		default: // SIZE_MEDIUM
			return 14
		}
	}
	characterWidth := func(machine *Machine, receiver Reference) int32 {
		width := (height(machine, receiver) + 1) / 2
		if fontMetric(machine, receiver, styleKey)&1 != 0 { // STYLE_BOLD
			width++
		}
		return width
	}
	register(MethodKey{"javax/microedition/lcdui/Font", "getHeight", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(height(machine, receiver)), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Font", "getBaselinePosition", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(height(machine, receiver) - 3), HasValue: true}, nil
	})
	for name, key := range map[string]FieldKey{"getFace": faceKey, "getStyle": styleKey, "getSize": sizeKey} {
		name, key := name, key
		register(MethodKey{"javax/microedition/lcdui/Font", name, "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			return NativeResult{Value: IntValue(fontMetric(machine, receiver, key)), HasValue: true}, nil
		})
	}
	for name, mask := range map[string]int32{"isBold": 1, "isItalic": 2, "isUnderlined": 4} {
		name, mask := name, mask
		register(MethodKey{"javax/microedition/lcdui/Font", name, "()Z"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			return NativeResult{Value: IntValue(boolInt(fontMetric(machine, receiver, styleKey)&mask != 0)), HasValue: true}, nil
		})
	}
	register(MethodKey{"javax/microedition/lcdui/Font", "isPlain", "()Z"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(boolInt(fontMetric(machine, receiver, styleKey) == 0)), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Font", "charWidth", "(C)I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(characterWidth(machine, receiver)), HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Font", "charsWidth", "([CII)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		characters, _ := arguments[0].Reference()
		if characters == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "characters are null"}
		}
		offset, _ := arguments[1].Int32()
		length, _ := arguments[2].Int32()
		arrayLength, err := machine.Heap.ArrayLength(characters)
		if err != nil {
			return NativeResult{}, err
		}
		if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(arrayLength) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "invalid character range"}
		}
		return NativeResult{Value: IntValue(length * characterWidth(machine, receiver)), HasValue: true}, nil
	})
	widthOfStringRange := func(machine *Machine, receiver Reference, arguments []Value, ranged bool) (NativeResult, error) {
		stringReference, _ := arguments[0].Reference()
		text, err := machine.Heap.String(stringReference)
		if err != nil {
			return NativeResult{}, err
		}
		units := utf16.Encode([]rune(text))
		start, length := int32(0), int32(len(units))
		if ranged {
			start, _ = arguments[1].Int32()
			length, _ = arguments[2].Int32()
		}
		if start < 0 || length < 0 || int64(start)+int64(length) > int64(len(units)) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "invalid font String range"}
		}
		return NativeResult{Value: IntValue(length * characterWidth(machine, receiver)), HasValue: true}, nil
	}
	register(MethodKey{"javax/microedition/lcdui/Font", "stringWidth", "(Ljava/lang/String;)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return widthOfStringRange(machine, receiver, arguments, false)
	})
	register(MethodKey{"javax/microedition/lcdui/Font", "substringWidth", "(Ljava/lang/String;II)I"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return widthOfStringRange(machine, receiver, arguments, true)
	})
}

func registerStringBufferNatives(register func(MethodKey, NativeMethod)) {
	contentKey := FieldKey{Owner: "java/lang/StringBuffer", Name: "content", Descriptor: "Ljava/lang/String;"}
	get := func(machine *Machine, receiver Reference) (string, error) {
		value, found, err := machine.Heap.GetField(receiver, contentKey)
		if err != nil || !found {
			return "", err
		}
		reference, err := value.Reference()
		if err != nil {
			return "", err
		}
		return machine.Heap.String(reference)
	}
	set := func(machine *Machine, receiver Reference, text string) error {
		return machine.Heap.PutField(receiver, contentKey, ReferenceValue(machine.Heap.AllocateString(text)))
	}
	register(MethodKey{"java/lang/StringBuffer", "<init>", "()V"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		return NativeResult{}, set(machine, receiver, "")
	})
	register(MethodKey{"java/lang/StringBuffer", "<init>", "(Ljava/lang/String;)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		reference, _ := arguments[0].Reference()
		text, err := machine.Heap.String(reference)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{}, set(machine, receiver, text)
	})
	appendText := func(machine *Machine, receiver Reference, suffix string) (NativeResult, error) {
		text, err := get(machine, receiver)
		if err != nil {
			return NativeResult{}, err
		}
		if err := set(machine, receiver, text+suffix); err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(receiver), HasValue: true}, nil
	}
	register(MethodKey{"java/lang/StringBuffer", "append", "(Ljava/lang/String;)Ljava/lang/StringBuffer;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		reference, _ := arguments[0].Reference()
		if reference == 0 {
			return appendText(machine, receiver, "null")
		}
		text, err := machine.Heap.String(reference)
		if err != nil {
			return NativeResult{}, err
		}
		return appendText(machine, receiver, text)
	})
	register(MethodKey{"java/lang/StringBuffer", "append", "(I)Ljava/lang/StringBuffer;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		return appendText(machine, receiver, strconv.FormatInt(int64(value), 10))
	})
	register(MethodKey{"java/lang/StringBuffer", "append", "(C)Ljava/lang/StringBuffer;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		return appendText(machine, receiver, string(rune(uint16(value))))
	})
	register(MethodKey{"java/lang/StringBuffer", "append", "(Z)Ljava/lang/StringBuffer;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		value, _ := arguments[0].Int32()
		return appendText(machine, receiver, strconv.FormatBool(value != 0))
	})
	register(MethodKey{"java/lang/StringBuffer", "append", "(Ljava/lang/Object;)Ljava/lang/StringBuffer;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		reference, _ := arguments[0].Reference()
		if reference == 0 {
			return appendText(machine, receiver, "null")
		}
		if text, err := machine.Heap.String(reference); err == nil {
			return appendText(machine, receiver, text)
		}
		className, err := machine.Heap.ClassName(reference)
		if err != nil {
			return NativeResult{}, err
		}
		if className == "java/lang/StringBuffer" {
			text, err := get(machine, reference)
			if err != nil {
				return NativeResult{}, err
			}
			return appendText(machine, receiver, text)
		}
		return appendText(machine, receiver, className)
	})
	register(MethodKey{"java/lang/StringBuffer", "toString", "()Ljava/lang/String;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		text, err := get(machine, receiver)
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(text)), HasValue: err == nil}, err
	})
	register(MethodKey{"java/lang/StringBuffer", "length", "()I"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		text, err := get(machine, receiver)
		return NativeResult{Value: IntValue(int32(len(utf16.Encode([]rune(text))))), HasValue: err == nil}, err
	})
	register(MethodKey{"java/lang/StringBuffer", "charAt", "(I)C"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := get(machine, receiver)
		if err != nil {
			return NativeResult{}, err
		}
		index, _ := arguments[0].Int32()
		units := utf16.Encode([]rune(text))
		if index < 0 || int(index) >= len(units) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "StringBuffer index"}
		}
		return NativeResult{Value: IntValue(int32(units[index])), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/StringBuffer", "delete", "(II)Ljava/lang/StringBuffer;"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := get(machine, receiver)
		if err != nil {
			return NativeResult{}, err
		}
		start, _ := arguments[0].Int32()
		end, _ := arguments[1].Int32()
		units := utf16.Encode([]rune(text))
		if end > int32(len(units)) {
			end = int32(len(units))
		}
		if start < 0 || end < start || int(start) > len(units) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "StringBuffer delete range"}
		}
		units = append(units[:start], units[end:]...)
		if err := set(machine, receiver, string(utf16.Decode(units))); err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(receiver), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/StringBuffer", "setCharAt", "(IC)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		text, err := get(machine, receiver)
		if err != nil {
			return NativeResult{}, err
		}
		index, _ := arguments[0].Int32()
		character, _ := arguments[1].Int32()
		units := utf16.Encode([]rune(text))
		if index < 0 || int(index) >= len(units) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/StringIndexOutOfBoundsException", Message: "StringBuffer index"}
		}
		units[index] = uint16(character)
		return NativeResult{}, set(machine, receiver, string(utf16.Decode(units)))
	})
}

package jvm

import (
	"context"
	"fmt"
	"strconv"
	"sync"
)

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

// NewCLDCNatives returns the minimal host library needed by the first MIDlet
// constructor path. More Java ME APIs are registered by their own modules.
func NewCLDCNatives(properties map[string]string) *NativeRegistry {
	registry := NewNativeRegistry()
	register := func(key MethodKey, method NativeMethod) {
		registry.methods[key] = method
	}
	noOpConstructor := func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	}
	register(MethodKey{"java/lang/Object", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"java/lang/Object", "getClass", "()Ljava/lang/Class;"}, func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
		className, err := machine.Heap.ClassName(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		return NativeResult{Value: ReferenceValue(machine.Heap.AllocateClassObject(className)), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/StringBuffer", "<init>", "()V"}, noOpConstructor)
	integerValue := FieldKey{Owner: "java/lang/Integer", Name: "value", Descriptor: "I"}
	register(MethodKey{"java/lang/Integer", "<init>", "(I)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		return NativeResult{}, machine.Heap.PutField(receiver, integerValue, arguments[0])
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
	register(MethodKey{"java/lang/Thread", "yield", "()V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"java/lang/Thread", "sleep", "(J)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
	})
	register(MethodKey{"javax/microedition/midlet/MIDlet", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "<init>", "(Z)V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "<init>", "()V"}, noOpConstructor)
	register(MethodKey{"javax/microedition/lcdui/game/GameCanvas", "getKeyCode", "(I)I"}, func(_ context.Context, _ *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		return NativeResult{Value: arguments[0], HasValue: true}, nil
	})
	register(MethodKey{"javax/microedition/lcdui/Canvas", "setFullScreenMode", "(Z)V"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{}, nil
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
	register(MethodKey{"javax/microedition/lcdui/Display", "vibrate", "(I)Z"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		return NativeResult{Value: IntValue(0), HasValue: true}, nil
	})
	register(MethodKey{"java/lang/System", "currentTimeMillis", "()J"}, func(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
		// A host clock will be injected when timing semantics are introduced.
		return NativeResult{Value: LongValue(0), HasValue: true}, nil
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

	propertyCopy := make(map[string]string, len(properties))
	for key, value := range properties {
		propertyCopy[key] = value
	}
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

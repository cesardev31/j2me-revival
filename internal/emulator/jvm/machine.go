package jvm

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/j2me-revival/j2me-revival/internal/emulator/bytecode"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classloader"
)

// Machine owns one isolated JVM heap, static field space, and native boundary.
type Machine struct {
	Loader  classloader.Loader
	Heap    *Heap
	Natives *NativeRegistry

	interpreter *Interpreter
	decodedMu   sync.RWMutex
	decoded     map[*classfile.Code][]cachedInstruction
	staticsMu   sync.RWMutex
	statics     map[FieldKey]Value
	initMu      sync.Mutex
	initialized map[string]classInitialization
	runnableMu  sync.Mutex
	runnables   []Reference
	resolveMu   sync.RWMutex
	resolved    map[MethodKey]resolvedMethod
	fieldOwners map[FieldKey]string
}

type resolvedMethod struct {
	class  *classfile.Class
	method *classfile.Member
	found  bool
}

// EnqueueRunnable schedules a Java Runnable for the future cooperative scheduler.
func (m *Machine) EnqueueRunnable(reference Reference) error {
	if reference == 0 {
		return fmt.Errorf("cannot enqueue null Runnable")
	}
	if _, err := m.Heap.ClassName(reference); err != nil {
		return err
	}
	m.runnableMu.Lock()
	m.runnables = append(m.runnables, reference)
	m.runnableMu.Unlock()
	return nil
}

func (m *Machine) PendingRunnableCount() int {
	m.runnableMu.Lock()
	defer m.runnableMu.Unlock()
	return len(m.runnables)
}

// DequeueRunnable returns the next cooperatively scheduled Runnable.
func (m *Machine) DequeueRunnable() (Reference, bool) {
	m.runnableMu.Lock()
	defer m.runnableMu.Unlock()
	if len(m.runnables) == 0 {
		return 0, false
	}
	reference := m.runnables[0]
	copy(m.runnables, m.runnables[1:])
	m.runnables = m.runnables[:len(m.runnables)-1]
	return reference, true
}

type classInitialization uint8

const (
	classInitializing classInitialization = iota + 1
	classInitialized
)

// MachineResult describes a bounded call-stack execution.
type MachineResult struct {
	Reason       StopReason
	Instructions uint64
	Depth        int
	Sleep        time.Duration
	Value        Value
	HasValue     bool
}

// Execution preserves a JVM call stack between cooperative instruction slices.
// It is owned by one scheduler goroutine at a time.
type Execution struct {
	machine  *Machine
	frames   []*Frame
	finished bool
	result   MachineResult
}

// CurrentLocation reports the suspended top frame for diagnostics after a
// bounded run or cancellation.
func (e *Execution) CurrentLocation() (className, methodName string, pc uint32, ok bool) {
	if e == nil || len(e.frames) == 0 {
		return "", "", 0, false
	}
	frame := e.frames[len(e.frames)-1]
	return frame.Class.Name, frame.Method.Name, frame.pc, true
}

// MissingMethodError is a linkage boundary that can be satisfied by either an
// application class or a registered host implementation.
type MissingMethodError struct {
	ClassName  string
	Name       string
	Descriptor string
}

// JavaException crosses native boundaries and is dispatched through the
// current method's JVM exception table.
type JavaException struct {
	ClassName string
	Message   string
}

// SleepRequest yields one Java execution without blocking the other
// cooperatively scheduled Runnables in the same MIDlet.
type SleepRequest struct{ Duration time.Duration }

func (e *SleepRequest) Error() string { return fmt.Sprintf("sleep for %s", e.Duration) }

func (e *JavaException) Error() string {
	return fmt.Sprintf("%s: %s", e.ClassName, e.Message)
}

func (e *MissingMethodError) Error() string {
	return fmt.Sprintf("method not found: %s.%s%s", e.ClassName, e.Name, e.Descriptor)
}

func NewMachine(loader classloader.Loader, heap *Heap, natives *NativeRegistry) *Machine {
	if heap == nil {
		heap = NewHeap()
	}
	if natives == nil {
		natives = NewNativeRegistry()
	}
	return &Machine{Loader: loader, Heap: heap, Natives: natives, interpreter: NewInterpreter(), decoded: make(map[*classfile.Code][]cachedInstruction), statics: make(map[FieldKey]Value), initialized: make(map[string]classInitialization), resolved: make(map[MethodKey]resolvedMethod), fieldOwners: make(map[FieldKey]string)}
}

// Start creates a resumable method execution.
func (m *Machine) Start(ctx context.Context, class *classfile.Class, method *classfile.Member, arguments []Value) (*Execution, error) {
	if m.Loader == nil || m.Heap == nil || m.Natives == nil {
		return nil, fmt.Errorf("machine dependencies are not configured")
	}
	initial, err := NewFrame(class, method, arguments)
	if err != nil {
		return nil, err
	}
	initial.decoded = m.instructionCache(method.Code)
	frames := []*Frame{initial}
	if method.Name != "<clinit>" {
		if _, err := m.ensureInitialized(ctx, class.Name, &frames); err != nil {
			return nil, err
		}
	}
	return &Execution{machine: m, frames: frames}, nil
}

// Execute starts a Java method and runs one bounded slice. Use Start directly
// when the caller needs to resume after StopBudgetExhausted.
func (m *Machine) Execute(ctx context.Context, class *classfile.Class, method *classfile.Member, arguments []Value, budget uint64) (MachineResult, error) {
	execution, err := m.Start(ctx, class, method, arguments)
	if err != nil {
		return MachineResult{}, err
	}
	return execution.Run(ctx, budget)
}

// CollectGarbage reclaims unreachable emulated Java objects once the heap
// reaches its allocation interval. It must be called while executions are
// suspended between cooperative slices.
func (m *Machine) CollectGarbage(extraRoots []Reference, executions ...*Execution) GCStats {
	if m == nil || m.Heap == nil || !m.Heap.CollectionDue() {
		return GCStats{}
	}
	roots := append([]Reference(nil), extraRoots...)
	appendValue := func(value Value) {
		if value.kind == ValueReference && value.raw != 0 {
			roots = append(roots, Reference(value.raw))
		}
	}
	m.staticsMu.RLock()
	for _, value := range m.statics {
		appendValue(value)
	}
	m.staticsMu.RUnlock()
	m.runnableMu.Lock()
	roots = append(roots, m.runnables...)
	m.runnableMu.Unlock()
	for _, execution := range executions {
		if execution == nil {
			continue
		}
		for _, frame := range execution.frames {
			for _, value := range frame.locals {
				appendValue(value)
			}
			for _, value := range frame.stack {
				appendValue(value)
			}
			if frame.hasResult {
				appendValue(frame.result)
			}
		}
		if execution.finished && execution.result.HasValue {
			appendValue(execution.result.Value)
		}
	}
	return m.Heap.Collect(roots)
}

// Run advances an existing call stack by at most budget instructions.
func (e *Execution) Run(ctx context.Context, budget uint64) (MachineResult, error) {
	if e == nil || e.machine == nil {
		return MachineResult{}, fmt.Errorf("valid execution is required")
	}
	if budget == 0 {
		return MachineResult{}, fmt.Errorf("instruction budget must be positive")
	}
	if e.finished {
		return e.result, nil
	}
	m := e.machine
	frames := e.frames
	defer func() { e.frames = frames }()
	for executed := uint64(0); executed < budget; executed++ {
		if executed&0xff == 0 {
			if err := ctx.Err(); err != nil {
				return MachineResult{Instructions: executed, Depth: len(frames)}, err
			}
		}
		frame := frames[len(frames)-1]
		instruction, err := m.decodeInstruction(frame)
		if err != nil {
			return MachineResult{Instructions: executed, Depth: len(frames)}, err
		}
		if isRuntimeOpcode(instruction.Opcode) {
			if err := m.executeRuntime(ctx, &frames, frame, instruction); err != nil {
				var sleep *SleepRequest
				if errors.As(err, &sleep) {
					return MachineResult{Reason: StopSleeping, Instructions: executed + 1, Depth: len(frames), Sleep: sleep.Duration}, nil
				}
				if handled, dispatchErr := m.handleJavaException(ctx, &frames, err); dispatchErr != nil {
					return MachineResult{Instructions: executed, Depth: len(frames)}, dispatchErr
				} else if handled {
					continue
				}
				return MachineResult{Instructions: executed, Depth: len(frames)}, fmt.Errorf("execute %s.%s pc=%d %s: %w", frame.Class.Name, frame.Method.Name, frame.pc, instruction.Mnemonic, err)
			}
		} else {
			if err := m.interpreter.stepDecoded(frame, instruction); err != nil {
				return MachineResult{Instructions: executed, Depth: len(frames)}, err
			}
		}

		for len(frames) > 0 && frames[len(frames)-1].returned {
			completed := frames[len(frames)-1]
			frames = frames[:len(frames)-1]
			if completed.initializesClass != "" {
				m.initMu.Lock()
				m.initialized[completed.initializesClass] = classInitialized
				m.initMu.Unlock()
			}
			if len(frames) == 0 {
				e.finished = true
				e.result = MachineResult{Reason: StopReturned, Instructions: executed + 1, Value: completed.result, HasValue: completed.hasResult}
				return e.result, nil
			}
			if completed.hasResult {
				if err := frames[len(frames)-1].push(completed.result); err != nil {
					return MachineResult{Instructions: executed + 1, Depth: len(frames)}, err
				}
			}
		}
	}
	return MachineResult{Reason: StopBudgetExhausted, Instructions: budget, Depth: len(frames)}, nil
}

func (m *Machine) decodeInstruction(frame *Frame) (bytecode.Instruction, error) {
	if frame.pc >= uint32(len(frame.decoded)) {
		return bytecode.Instruction{}, fmt.Errorf("program counter %d outside bytecode", frame.pc)
	}
	cached := &frame.decoded[frame.pc]
	if cached.valid {
		return cached.instruction, nil
	}
	instruction, err := (bytecode.StandardDecoder{}).Decode(frame.Method.Code.Bytecode, frame.pc)
	if err != nil {
		return bytecode.Instruction{}, err
	}
	cached.instruction = instruction
	cached.valid = true
	return instruction, nil
}

func (m *Machine) instructionCache(code *classfile.Code) []cachedInstruction {
	m.decodedMu.RLock()
	cache := m.decoded[code]
	m.decodedMu.RUnlock()
	if cache != nil {
		return cache
	}
	m.decodedMu.Lock()
	defer m.decodedMu.Unlock()
	cache = m.decoded[code]
	if cache == nil {
		cache = make([]cachedInstruction, len(code.Bytecode))
		m.decoded[code] = cache
	}
	return cache
}

func (m *Machine) handleJavaException(ctx context.Context, frames *[]*Frame, failure error) (bool, error) {
	var exception *JavaException
	if !errors.As(failure, &exception) {
		return false, nil
	}
	stack := *frames
	for frameIndex := len(stack) - 1; frameIndex >= 0; frameIndex-- {
		frame := stack[frameIndex]
		checkPC := frame.pc
		if frameIndex+1 < len(stack) && stack[frameIndex+1].callerPCValid {
			checkPC = stack[frameIndex+1].callerPC
		}
		for _, handler := range frame.Method.Code.Exceptions {
			if checkPC < uint32(handler.StartPC) || checkPC >= uint32(handler.EndPC) {
				continue
			}
			matches := handler.CatchType == 0
			if !matches {
				catchClass, ok := frame.Class.Pool.ClassName(handler.CatchType)
				if !ok {
					return false, fmt.Errorf("invalid exception catch type %d", handler.CatchType)
				}
				var err error
				matches, err = m.isAssignable(ctx, exception.ClassName, catchClass)
				if err != nil {
					return false, err
				}
			}
			if !matches {
				continue
			}
			if os.Getenv("J2ME_REVIVAL_TRACE_EXCEPTIONS") != "" {
				fmt.Fprintf(os.Stderr, "j2me caught exception: %s.%s pc=%d: %s\n", frame.Class.Name, frame.Method.Name, checkPC, exception)
			}
			for _, discarded := range stack[frameIndex+1:] {
				if discarded.initializesClass != "" {
					m.initMu.Lock()
					delete(m.initialized, discarded.initializesClass)
					m.initMu.Unlock()
				}
			}
			stack = stack[:frameIndex+1]
			reference, err := m.Heap.AllocateObject(exception.ClassName)
			if err != nil {
				return false, err
			}
			frame.stack = frame.stack[:0]
			frame.stackSlots = 0
			if err := frame.push(ReferenceValue(reference)); err != nil {
				return false, err
			}
			frame.pc = uint32(handler.HandlerPC)
			*frames = stack
			return true, nil
		}
	}
	return false, nil
}

func isRuntimeOpcode(opcode byte) bool {
	return opcode == 0x12 || opcode == 0x13 || opcode == 0x14 || opcode >= 0x2e && opcode <= 0x35 || opcode >= 0x4f && opcode <= 0x56 || opcode >= 0xb2 && opcode <= 0xb9 || opcode >= 0xbb && opcode <= 0xbe || opcode == 0xc0 || opcode == 0xc1 || opcode == 0xc5
}

func (m *Machine) executeRuntime(ctx context.Context, frames *[]*Frame, frame *Frame, instruction bytecode.Instruction) error {
	index := constantIndex(instruction)
	switch instruction.Opcode {
	case 0x12, 0x13, 0x14:
		value, err := m.loadConstant(frame.Class.Pool, index, instruction.Opcode)
		if err != nil {
			return err
		}
		if err := frame.push(value); err != nil {
			return err
		}
		frame.pc += instruction.Size()
	case 0xbb:
		className, ok := frame.Class.Pool.ClassName(index)
		if !ok {
			return fmt.Errorf("invalid class constant %d", index)
		}
		if !isHostClass(className) {
			if scheduled, err := m.ensureInitialized(ctx, className, frames); err != nil {
				return err
			} else if scheduled {
				return nil
			}
		}
		reference, err := m.Heap.AllocateObject(className)
		if err != nil {
			return err
		}
		if err := frame.push(ReferenceValue(reference)); err != nil {
			return err
		}
		frame.pc += instruction.Size()
	case 0xb2, 0xb3, 0xb4, 0xb5:
		return m.executeField(ctx, frames, frame, instruction, index)
	case 0xb6, 0xb7, 0xb8, 0xb9:
		return m.executeInvoke(ctx, frames, frame, instruction, index)
	case 0xbc, 0xbd, 0xbe, 0x2e, 0x2f, 0x30, 0x32, 0x33, 0x34, 0x35, 0x4f, 0x50, 0x51, 0x53, 0x54, 0x55, 0x56:
		return m.executeArray(frame, instruction, index)
	case 0xc0, 0xc1:
		return m.executeTypeCheck(ctx, frame, instruction, index)
	case 0xc5:
		return m.executeMultiArray(frame, instruction, index)
	}
	return nil
}

func (m *Machine) executeMultiArray(frame *Frame, instruction bytecode.Instruction, index uint16) error {
	if len(instruction.Operands) != 3 {
		return fmt.Errorf("multianewarray requires three operands")
	}
	descriptor, ok := frame.Class.Pool.ClassName(index)
	if !ok || !strings.HasPrefix(descriptor, "[") {
		return fmt.Errorf("invalid multianewarray class constant %d", index)
	}
	dimensions := int(instruction.Operands[2])
	availableDimensions := 0
	for availableDimensions < len(descriptor) && descriptor[availableDimensions] == '[' {
		availableDimensions++
	}
	if dimensions == 0 || dimensions > availableDimensions {
		return fmt.Errorf("invalid multianewarray dimensions %d for %s", dimensions, descriptor)
	}

	lengths := make([]int32, dimensions)
	for dimension := dimensions - 1; dimension >= 0; dimension-- {
		length, err := popInt(frame)
		if err != nil {
			return err
		}
		if length < 0 {
			return &JavaException{ClassName: "java/lang/NegativeArraySizeException", Message: fmt.Sprintf("dimension %d has length %d", dimension, length)}
		}
		lengths[dimension] = length
	}

	reference, err := m.allocateMultiArray(descriptor, lengths, 0)
	if err != nil {
		return err
	}
	if err := frame.push(ReferenceValue(reference)); err != nil {
		return err
	}
	frame.pc += instruction.Size()
	return nil
}

func (m *Machine) allocateMultiArray(descriptor string, lengths []int32, dimension int) (Reference, error) {
	if descriptor == "" || descriptor[0] != '[' || dimension >= len(lengths) {
		return 0, fmt.Errorf("invalid multidimensional array descriptor %q", descriptor)
	}
	component := descriptor[1:]
	reference, err := m.Heap.AllocateArray(component, lengths[dimension])
	if err != nil {
		return 0, err
	}
	if dimension+1 == len(lengths) {
		return reference, nil
	}
	for index := int32(0); index < lengths[dimension]; index++ {
		child, err := m.allocateMultiArray(component, lengths, dimension+1)
		if err != nil {
			return 0, err
		}
		if err := m.Heap.ArrayStore(reference, index, ReferenceValue(child)); err != nil {
			return 0, err
		}
	}
	return reference, nil
}

func (m *Machine) executeTypeCheck(ctx context.Context, frame *Frame, instruction bytecode.Instruction, index uint16) error {
	target, ok := frame.Class.Pool.ClassName(index)
	if !ok {
		return fmt.Errorf("invalid type constant %d", index)
	}
	reference, err := popReference(frame)
	if err != nil {
		return err
	}
	assignable := reference == 0
	if reference != 0 {
		actual, err := m.Heap.ClassName(reference)
		if err != nil {
			return err
		}
		assignable, err = m.isAssignable(ctx, actual, target)
		if err != nil {
			return err
		}
	}
	if instruction.Opcode == 0xc0 {
		if !assignable {
			return fmt.Errorf("cannot cast reference %d to %s", reference, target)
		}
		err = frame.push(ReferenceValue(reference))
	} else {
		if reference == 0 {
			assignable = false
		}
		value := int32(0)
		if assignable {
			value = 1
		}
		err = frame.push(IntValue(value))
	}
	if err == nil {
		frame.pc += instruction.Size()
	}
	return err
}

func (m *Machine) isAssignable(ctx context.Context, actual, target string) (bool, error) {
	if actual == target || target == "java/lang/Object" {
		return true, nil
	}
	if strings.HasPrefix(actual, "[") {
		return actual == target, nil
	}
	queue := []string{actual}
	visited := make(map[string]struct{})
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		if current == target {
			return true, nil
		}
		if _, seen := visited[current]; seen {
			continue
		}
		visited[current] = struct{}{}
		if isHostClass(current) {
			if parent := hostSuperclass(current); parent != "" {
				queue = append(queue, parent)
			}
			continue
		}
		class, err := m.Loader.Load(ctx, current)
		if err != nil {
			return false, err
		}
		if class.SuperName != "" {
			queue = append(queue, class.SuperName)
		}
		queue = append(queue, class.Interfaces...)
	}
	return false, nil
}

func (m *Machine) executeArray(frame *Frame, instruction bytecode.Instruction, index uint16) error {
	var err error
	switch instruction.Opcode {
	case 0xbc:
		length, popErr := popInt(frame)
		if popErr != nil {
			return popErr
		}
		component, ok := primitiveArrayComponent(instruction.Operands[0])
		if !ok {
			return fmt.Errorf("unsupported newarray type %d", instruction.Operands[0])
		}
		reference, allocateErr := m.Heap.AllocateArray(component, length)
		if allocateErr != nil {
			return allocateErr
		}
		err = frame.push(ReferenceValue(reference))
	case 0xbd:
		length, popErr := popInt(frame)
		if popErr != nil {
			return popErr
		}
		className, ok := frame.Class.Pool.ClassName(index)
		if !ok {
			return fmt.Errorf("invalid array class constant %d", index)
		}
		component := "L" + className + ";"
		if strings.HasPrefix(className, "[") {
			component = className
		}
		reference, allocateErr := m.Heap.AllocateArray(component, length)
		if allocateErr != nil {
			return allocateErr
		}
		err = frame.push(ReferenceValue(reference))
	case 0xbe:
		reference, popErr := popReference(frame)
		if popErr != nil {
			return popErr
		}
		length, lengthErr := m.Heap.ArrayLength(reference)
		if lengthErr != nil {
			return lengthErr
		}
		err = frame.push(IntValue(length))
	case 0x2e, 0x2f, 0x30, 0x32, 0x33, 0x34, 0x35:
		arrayIndex, popErr := popInt(frame)
		if popErr != nil {
			return popErr
		}
		reference, popErr := popReference(frame)
		if popErr != nil {
			return popErr
		}
		value, component, loadErr := m.Heap.ArrayLoad(reference, arrayIndex)
		if loadErr != nil {
			return loadErr
		}
		if !arrayOpcodeMatches(instruction.Opcode, component) {
			return fmt.Errorf("%s cannot load from %s array", instruction.Mnemonic, component)
		}
		err = frame.push(value)
	case 0x4f, 0x50, 0x51, 0x53, 0x54, 0x55, 0x56:
		kind := arrayOpcodeKind(instruction.Opcode)
		value, popErr := popKind(frame, kind)
		if popErr != nil {
			return popErr
		}
		arrayIndex, popErr := popInt(frame)
		if popErr != nil {
			return popErr
		}
		reference, popErr := popReference(frame)
		if popErr != nil {
			return popErr
		}
		_, component, loadErr := m.Heap.ArrayLoad(reference, arrayIndex)
		if loadErr != nil {
			return loadErr
		}
		if !arrayOpcodeMatches(instruction.Opcode, component) {
			return fmt.Errorf("%s cannot store into %s array", instruction.Mnemonic, component)
		}
		err = m.Heap.ArrayStore(reference, arrayIndex, value)
	}
	if err == nil {
		frame.pc += instruction.Size()
	}
	return err
}

func primitiveArrayComponent(arrayType byte) (string, bool) {
	components := map[byte]string{4: "Z", 5: "C", 6: "F", 7: "D", 8: "B", 9: "S", 10: "I", 11: "J"}
	component, ok := components[arrayType]
	return component, ok
}

func arrayOpcodeKind(opcode byte) ValueKind {
	if opcode == 0x2f || opcode == 0x50 {
		return ValueLong
	}
	if opcode == 0x30 || opcode == 0x51 {
		return ValueFloat
	}
	if opcode == 0x31 || opcode == 0x52 {
		return ValueDouble
	}
	if opcode == 0x32 || opcode == 0x53 {
		return ValueReference
	}
	return ValueInt
}

func arrayOpcodeMatches(opcode byte, component string) bool {
	switch opcode {
	case 0x2e, 0x4f:
		return component == "I"
	case 0x2f, 0x50:
		return component == "J"
	case 0x30, 0x51:
		return component == "F"
	case 0x31, 0x52:
		return component == "D"
	case 0x32, 0x53:
		return strings.HasPrefix(component, "L") || strings.HasPrefix(component, "[")
	case 0x33, 0x54:
		return component == "B" || component == "Z"
	case 0x34, 0x55:
		return component == "C"
	case 0x35, 0x56:
		return component == "S"
	default:
		return false
	}
}

func (m *Machine) loadConstant(pool classfile.ConstantPool, index uint16, opcode byte) (Value, error) {
	constant, err := pool.Entry(index)
	if err != nil {
		return Value{}, err
	}
	switch constant.Tag {
	case classfile.ConstantInteger:
		if opcode == 0x14 {
			return Value{}, fmt.Errorf("ldc2_w cannot load integer")
		}
		return IntValue(int32(constant.Bits)), nil
	case classfile.ConstantLong:
		if opcode != 0x14 {
			return Value{}, fmt.Errorf("long constant requires ldc2_w")
		}
		return LongValue(int64(constant.Bits)), nil
	case classfile.ConstantFloat:
		if opcode == 0x14 {
			return Value{}, fmt.Errorf("ldc2_w cannot load float")
		}
		return FloatValue(math.Float32frombits(uint32(constant.Bits))), nil
	case classfile.ConstantDouble:
		if opcode != 0x14 {
			return Value{}, fmt.Errorf("double constant requires ldc2_w")
		}
		return DoubleValue(math.Float64frombits(constant.Bits)), nil
	case classfile.ConstantString:
		text, ok := pool.UTF8(constant.First)
		if !ok {
			return Value{}, fmt.Errorf("invalid String constant %d", index)
		}
		return ReferenceValue(m.Heap.AllocateString(text)), nil
	default:
		return Value{}, fmt.Errorf("constant tag %d is not supported by ldc", constant.Tag)
	}
}

func (m *Machine) executeField(ctx context.Context, frames *[]*Frame, frame *Frame, instruction bytecode.Instruction, index uint16) error {
	reference, err := frame.Class.Pool.MemberReference(index)
	if err != nil || reference.Tag != classfile.ConstantFieldRef {
		return fmt.Errorf("invalid field reference %d", index)
	}
	owner, err := m.resolveFieldOwner(ctx, reference.ClassName, reference.Name, reference.Descriptor)
	if err != nil {
		return err
	}
	key := FieldKey{Owner: owner, Name: reference.Name, Descriptor: reference.Descriptor}
	if instruction.Opcode == 0xb2 || instruction.Opcode == 0xb3 {
		if scheduled, err := m.ensureInitialized(ctx, owner, frames); err != nil {
			return err
		} else if scheduled {
			return nil
		}
	}
	fieldType, next, err := parseType(reference.Descriptor, 0, false)
	if err != nil || next != len(reference.Descriptor) {
		return fmt.Errorf("invalid field descriptor %q", reference.Descriptor)
	}
	kind, err := valueKindForType(fieldType)
	if err != nil {
		return err
	}
	switch instruction.Opcode {
	case 0xb2:
		value := m.staticValue(key, kind)
		err = frame.push(value)
	case 0xb3:
		var value Value
		value, err = popKind(frame, kind)
		if err == nil {
			m.staticsMu.Lock()
			m.statics[key] = value
			m.staticsMu.Unlock()
		}
	case 0xb4:
		var object Reference
		object, err = popReference(frame)
		if err == nil {
			var value Value
			var found bool
			value, found, err = m.Heap.GetField(object, key)
			if err == nil && !found {
				value = defaultValue(kind)
			}
			if err == nil {
				err = frame.push(value)
			}
		}
	case 0xb5:
		var value Value
		value, err = popKind(frame, kind)
		if err == nil {
			var object Reference
			object, err = popReference(frame)
			if err == nil {
				err = m.Heap.PutField(object, key, value)
			}
		}
	}
	if err == nil {
		frame.pc += instruction.Size()
	}
	return err
}

func (m *Machine) resolveFieldOwner(ctx context.Context, className, name, descriptor string) (string, error) {
	key := FieldKey{Owner: className, Name: name, Descriptor: descriptor}
	m.resolveMu.RLock()
	owner, cached := m.fieldOwners[key]
	m.resolveMu.RUnlock()
	if cached {
		return owner, nil
	}
	owner = className
	if !isHostClass(className) {
		for current := className; current != "" && !isHostClass(current); {
			class, err := m.Loader.Load(ctx, current)
			if err != nil {
				return "", err
			}
			if _, found := class.FindField(name, descriptor); found {
				owner = current
				break
			}
			current = class.SuperName
		}
	}
	m.resolveMu.Lock()
	m.fieldOwners[key] = owner
	m.resolveMu.Unlock()
	return owner, nil
}

func (m *Machine) executeInvoke(ctx context.Context, frames *[]*Frame, caller *Frame, instruction bytecode.Instruction, index uint16) error {
	site := &caller.decoded[caller.pc].invocation
	reference, descriptor := site.reference, site.descriptor
	if !site.valid {
		var err error
		reference, err = caller.Class.Pool.MemberReference(index)
		if err != nil || reference.Tag == classfile.ConstantFieldRef {
			return fmt.Errorf("invalid method reference %d", index)
		}
		descriptor, err = ParseMethodDescriptor(reference.Descriptor)
		if err != nil {
			return err
		}
		site.reference = reference
		site.descriptor = descriptor
		site.valid = true
	}
	var err error
	if instruction.Opcode == 0xb8 {
		if scheduled, err := m.ensureInitialized(ctx, reference.ClassName, frames); err != nil {
			return err
		} else if scheduled {
			return nil
		}
	}
	arguments := make([]Value, len(descriptor.Parameters))
	for parameter := len(descriptor.Parameters) - 1; parameter >= 0; parameter-- {
		kind, err := valueKindForType(descriptor.Parameters[parameter])
		if err != nil {
			return err
		}
		arguments[parameter], err = popKind(caller, kind)
		if err != nil {
			return err
		}
	}
	static := instruction.Opcode == 0xb8
	receiver := Reference(0)
	if !static {
		receiver, err = popReference(caller)
		if err != nil {
			return err
		}
		if receiver == 0 {
			return &JavaException{ClassName: "java/lang/NullPointerException", Message: fmt.Sprintf("invoke %s.%s%s on null", reference.ClassName, reference.Name, reference.Descriptor)}
		}
	}

	key := MethodKey{ClassName: reference.ClassName, Name: reference.Name, Descriptor: reference.Descriptor}
	if instruction.Opcode != 0xb6 && instruction.Opcode != 0xb9 {
		if native, ok := m.Natives.lookup(key); ok {
			result, err := native(ctx, m, receiver, arguments)
			if err != nil {
				var sleep *SleepRequest
				if errors.As(err, &sleep) {
					caller.pc += instruction.Size()
				}
				return err
			}
			if err := validateNativeResult(descriptor.Return, result); err != nil {
				return fmt.Errorf("native %s.%s%s: %w", key.ClassName, key.Name, key.Descriptor, err)
			}
			if result.HasValue {
				if err := caller.push(result.Value); err != nil {
					return err
				}
			}
			caller.pc += instruction.Size()
			return nil
		}
	}

	startClass := reference.ClassName
	if instruction.Opcode == 0xb6 || instruction.Opcode == 0xb9 {
		startClass, err = m.Heap.ClassName(receiver)
		if err != nil {
			return err
		}
	}
	class, method, err := m.resolveMethod(ctx, startClass, reference.Name, reference.Descriptor)
	if err != nil {
		if instruction.Opcode != 0xb6 && instruction.Opcode != 0xb9 {
			return err
		}
		native, found, nativeErr := m.resolveVirtualNative(ctx, startClass, reference.Name, reference.Descriptor)
		if nativeErr != nil {
			return nativeErr
		}
		if !found {
			native, found = m.Natives.lookup(key)
			if !found {
				return err
			}
		}
		result, nativeErr := native(ctx, m, receiver, arguments)
		if nativeErr != nil {
			var sleep *SleepRequest
			if errors.As(nativeErr, &sleep) {
				caller.pc += instruction.Size()
			}
			return nativeErr
		}
		if nativeErr := validateNativeResult(descriptor.Return, result); nativeErr != nil {
			return nativeErr
		}
		if result.HasValue {
			if nativeErr := caller.push(result.Value); nativeErr != nil {
				return nativeErr
			}
		}
		caller.pc += instruction.Size()
		return nil
	}
	locals := arguments
	if !static {
		locals = append([]Value{ReferenceValue(receiver)}, arguments...)
	}
	callee, err := NewFrame(class, method, locals)
	if err != nil {
		return err
	}
	callee.decoded = m.instructionCache(method.Code)
	callee.callerPC = caller.pc
	callee.callerPCValid = true
	caller.pc += instruction.Size()
	*frames = append(*frames, callee)
	return nil
}

func (m *Machine) resolveVirtualNative(ctx context.Context, className, name, descriptor string) (NativeMethod, bool, error) {
	for current := className; current != ""; {
		if native, found := m.Natives.lookup(MethodKey{ClassName: current, Name: name, Descriptor: descriptor}); found {
			return native, true, nil
		}
		if isHostClass(current) {
			current = hostSuperclass(current)
			continue
		}
		class, err := m.Loader.Load(ctx, current)
		if err != nil {
			return nil, false, err
		}
		current = class.SuperName
	}
	return nil, false, nil
}

func validateNativeResult(returnType JVMType, result NativeResult) error {
	if returnType.Kind == TypeVoid {
		if result.HasValue {
			return fmt.Errorf("void method returned a value")
		}
		return nil
	}
	if !result.HasValue {
		return fmt.Errorf("non-void method returned no value")
	}
	kind, err := valueKindForType(returnType)
	if err != nil {
		return err
	}
	if result.Value.kind != kind {
		return fmt.Errorf("returned %s, want %s", result.Value.kind, kind)
	}
	return nil
}

func (m *Machine) resolveMethod(ctx context.Context, className, name, descriptor string) (*classfile.Class, *classfile.Member, error) {
	key := MethodKey{ClassName: className, Name: name, Descriptor: descriptor}
	m.resolveMu.RLock()
	resolved, cached := m.resolved[key]
	m.resolveMu.RUnlock()
	if cached {
		if resolved.found {
			return resolved.class, resolved.method, nil
		}
		return nil, nil, &MissingMethodError{ClassName: className, Name: name, Descriptor: descriptor}
	}
	for current := className; current != ""; {
		if isHostClass(current) {
			break
		}
		class, err := m.Loader.Load(ctx, current)
		if err != nil {
			return nil, nil, err
		}
		if method, found := class.FindMethod(name, descriptor); found {
			m.resolveMu.Lock()
			m.resolved[key] = resolvedMethod{class: class, method: method, found: true}
			m.resolveMu.Unlock()
			return class, method, nil
		}
		current = class.SuperName
		if isHostClass(current) {
			break
		}
	}
	m.resolveMu.Lock()
	m.resolved[key] = resolvedMethod{}
	m.resolveMu.Unlock()
	return nil, nil, &MissingMethodError{ClassName: className, Name: name, Descriptor: descriptor}
}

func (m *Machine) ensureInitialized(ctx context.Context, className string, frames *[]*Frame) (bool, error) {
	if className == "" || isHostClass(className) || strings.HasPrefix(className, "[") {
		return false, nil
	}
	m.initMu.Lock()
	state := m.initialized[className]
	m.initMu.Unlock()
	if state == classInitialized || state == classInitializing {
		return false, nil
	}

	chain := make([]*classfile.Class, 0)
	for current := className; current != "" && !isHostClass(current); {
		m.initMu.Lock()
		state = m.initialized[current]
		m.initMu.Unlock()
		if state == classInitialized || state == classInitializing {
			break
		}
		class, err := m.Loader.Load(ctx, current)
		if err != nil {
			return false, err
		}
		chain = append(chain, class)
		current = class.SuperName
	}
	if len(chain) == 0 {
		return false, nil
	}
	for _, class := range chain {
		m.initMu.Lock()
		m.initialized[class.Name] = classInitializing
		m.initMu.Unlock()
		method, found := class.FindMethod("<clinit>", "()V")
		if !found {
			method = &classfile.Member{Name: "<clinit>", Descriptor: "()V", Code: &classfile.Code{Bytecode: []byte{0xb1}}}
		}
		frame, err := NewFrame(class, method, nil)
		if err != nil {
			return false, err
		}
		frame.decoded = m.instructionCache(method.Code)
		frame.initializesClass = class.Name
		if len(*frames) > 0 {
			frame.callerPC = (*frames)[len(*frames)-1].pc
			frame.callerPCValid = true
		}
		*frames = append(*frames, frame)
	}
	return true, nil
}

func (m *Machine) staticValue(key FieldKey, kind ValueKind) Value {
	m.staticsMu.RLock()
	value, found := m.statics[key]
	m.staticsMu.RUnlock()
	if found {
		return value
	}
	if key.Owner == "java/lang/System" && (key.Name == "out" || key.Name == "err") && key.Descriptor == "Ljava/io/PrintStream;" {
		reference, err := m.Heap.AllocateObject("java/io/PrintStream")
		if err == nil {
			value = ReferenceValue(reference)
			m.staticsMu.Lock()
			m.statics[key] = value
			m.staticsMu.Unlock()
			return value
		}
	}
	return defaultValue(kind)
}

func defaultValue(kind ValueKind) Value {
	switch kind {
	case ValueInt:
		return IntValue(0)
	case ValueLong:
		return LongValue(0)
	case ValueFloat:
		return FloatValue(0)
	case ValueDouble:
		return DoubleValue(0)
	case ValueReference:
		return ReferenceValue(0)
	default:
		return Value{}
	}
}

func constantIndex(instruction bytecode.Instruction) uint16 {
	if len(instruction.Operands) == 0 {
		return 0
	}
	if len(instruction.Operands) == 1 {
		return uint16(instruction.Operands[0])
	}
	return uint16(instruction.Operands[0])<<8 | uint16(instruction.Operands[1])
}

func isHostClass(name string) bool {
	return strings.HasPrefix(name, "java/") || strings.HasPrefix(name, "javax/") || strings.HasPrefix(name, "com/nokia/mid/ui/")
}

func hostSuperclass(name string) string {
	switch name {
	case "javax/microedition/lcdui/game/GameCanvas":
		return "javax/microedition/lcdui/Canvas"
	case "javax/microedition/lcdui/Canvas":
		return "javax/microedition/lcdui/Displayable"
	case "javax/microedition/lcdui/Displayable", "javax/microedition/lcdui/Font", "javax/microedition/midlet/MIDlet", "java/lang/String", "java/lang/Class", "java/lang/StringBuffer", "java/lang/Integer", "java/lang/Short", "java/util/Hashtable", "java/util/Random", "java/util/Vector", "java/util/Enumeration":
		return "java/lang/Object"
	case "java/io/ByteArrayInputStream", "java/io/DataInputStream":
		return "java/io/InputStream"
	case "java/io/ByteArrayOutputStream", "java/io/DataOutputStream":
		return "java/io/OutputStream"
	case "java/io/InputStream", "java/io/OutputStream", "java/io/PrintStream":
		return "java/lang/Object"
	case "com/nokia/mid/ui/DeviceControl", "com/nokia/mid/ui/DirectGraphics", "com/nokia/mid/ui/DirectUtils":
		return "java/lang/Object"
	case "java/lang/Thread":
		return "java/lang/Object"
	case "java/lang/NumberFormatException":
		return "java/lang/IllegalArgumentException"
	case "java/lang/IllegalArgumentException":
		return "java/lang/RuntimeException"
	case "java/lang/StringIndexOutOfBoundsException":
		return "java/lang/IndexOutOfBoundsException"
	case "java/lang/NullPointerException", "java/lang/ArrayStoreException", "java/lang/IndexOutOfBoundsException", "java/lang/ArrayIndexOutOfBoundsException", "java/lang/IllegalStateException", "java/lang/NegativeArraySizeException", "java/util/NoSuchElementException":
		return "java/lang/RuntimeException"
	case "java/lang/RuntimeException":
		return "java/lang/Exception"
	case "java/lang/Exception":
		return "java/lang/Throwable"
	case "java/lang/InterruptedException":
		return "java/lang/Exception"
	case "java/io/UnsupportedEncodingException", "java/io/EOFException", "java/io/UTFDataFormatException":
		return "java/io/IOException"
	case "java/io/IOException":
		return "java/lang/Exception"
	case "javax/microedition/media/MediaException":
		return "java/lang/Exception"
	case "java/lang/Throwable":
		return "java/lang/Object"
	case "javax/microedition/rms/RecordStoreNotFoundException", "javax/microedition/rms/InvalidRecordIDException", "javax/microedition/rms/RecordStoreNotOpenException":
		return "javax/microedition/rms/RecordStoreException"
	case "javax/microedition/rms/RecordStoreException":
		return "java/lang/Exception"
	case "javax/microedition/lcdui/Display", "javax/microedition/lcdui/Image", "javax/microedition/lcdui/Graphics":
		return "java/lang/Object"
	case "javax/microedition/media/Player", "javax/microedition/media/control/VolumeControl":
		return "java/lang/Object"
	case "javax/microedition/rms/RecordStore":
		return "java/lang/Object"
	default:
		return ""
	}
}

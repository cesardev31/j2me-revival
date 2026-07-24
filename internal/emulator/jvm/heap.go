package jvm

import (
	"fmt"
	"math/rand"
	"sync"
)

// FieldKey uniquely identifies a declared JVM field.
type FieldKey struct {
	Owner      string
	Name       string
	Descriptor string
}

type heapKind uint8

const (
	heapObject heapKind = iota + 1
	heapString
	heapArray
	heapClass
	heapInputStream
)

type heapEntry struct {
	kind             heapKind
	className        string
	fields           map[FieldKey]Value
	text             string
	representedClass string
	component        string
	elements         []Value
	stream           []byte
	streamPosition   int
	streamMark       int
	streamClosed     bool
	hashtable        map[hashtableKey]Reference
	hashtableKeys    map[hashtableKey]Reference
	randomSource     *rand.Rand
	vector           []Reference
	byteOutput       []byte
}

type hashtableKey struct {
	kind  string
	text  string
	value int64
}

// Heap owns emulated objects behind stable numeric references.
type Heap struct {
	mu                         sync.RWMutex
	next                       Reference
	entries                    map[Reference]*heapEntry
	allocationsSinceCollection int
	sweepers                   []func([]Reference)
}

const collectionAllocationInterval = 128

type GCStats struct {
	Before    int
	Live      int
	Collected int
}

func NewHeap() *Heap {
	return &Heap{next: 1, entries: make(map[Reference]*heapEntry)}
}

func (h *Heap) RegisterSweeper(sweeper func([]Reference)) {
	if sweeper == nil {
		return
	}
	h.mu.Lock()
	h.sweepers = append(h.sweepers, sweeper)
	h.mu.Unlock()
}

func (h *Heap) CollectionDue() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.allocationsSinceCollection >= collectionAllocationInterval
}

func (h *Heap) EntryCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.entries)
}

// Collect performs a stop-the-world mark-and-sweep over the emulated Java
// heap. Callers must provide every reference held outside heap entries.
func (h *Heap) Collect(roots []Reference) GCStats {
	h.mu.Lock()
	before := len(h.entries)
	marked := make(map[Reference]struct{}, before)
	stack := append([]Reference(nil), roots...)
	markValue := func(value Value) {
		if value.kind == ValueReference && value.raw != 0 {
			stack = append(stack, Reference(value.raw))
		}
	}
	for len(stack) > 0 {
		reference := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if reference == 0 {
			continue
		}
		if _, seen := marked[reference]; seen {
			continue
		}
		entry := h.entries[reference]
		if entry == nil {
			continue
		}
		marked[reference] = struct{}{}
		for _, value := range entry.fields {
			markValue(value)
		}
		for _, value := range entry.elements {
			markValue(value)
		}
		stack = append(stack, entry.vector...)
		for key, value := range entry.hashtable {
			stack = append(stack, value, entry.hashtableKeys[key])
		}
	}
	dead := make([]Reference, 0, before-len(marked))
	for reference := range h.entries {
		if _, live := marked[reference]; live {
			continue
		}
		dead = append(dead, reference)
		delete(h.entries, reference)
	}
	live := len(h.entries)
	h.allocationsSinceCollection = 0
	sweepers := append([]func([]Reference){}, h.sweepers...)
	h.mu.Unlock()
	if len(dead) > 0 {
		for _, sweeper := range sweepers {
			sweeper(dead)
		}
	}
	return GCStats{Before: before, Live: live, Collected: len(dead)}
}

func (h *Heap) AllocateObject(className string) (Reference, error) {
	if className == "" {
		return 0, fmt.Errorf("class name is required")
	}
	return h.allocate(&heapEntry{kind: heapObject, className: className, fields: make(map[FieldKey]Value)}), nil
}

func (h *Heap) AllocateString(value string) Reference {
	return h.allocate(&heapEntry{kind: heapString, className: "java/lang/String", fields: make(map[FieldKey]Value), text: value})
}

func (h *Heap) InitializeString(reference Reference, value string) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	entry.kind = heapString
	entry.className = "java/lang/String"
	entry.text = value
	return nil
}

func (h *Heap) AllocateClassObject(className string) Reference {
	return h.allocate(&heapEntry{kind: heapClass, className: "java/lang/Class", representedClass: className, fields: make(map[FieldKey]Value)})
}

func (h *Heap) InitializeHashtable(reference Reference) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	entry.hashtable = make(map[hashtableKey]Reference)
	entry.hashtableKeys = make(map[hashtableKey]Reference)
	return nil
}

func (h *Heap) InitializeRandom(reference Reference, seed int64) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	entry.randomSource = rand.New(rand.NewSource(seed))
	return nil
}

func (h *Heap) InitializeVector(reference Reference, capacity int32) error {
	if reference == 0 || capacity < 0 {
		return fmt.Errorf("invalid Vector capacity")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	entry.vector = make([]Reference, 0, capacity)
	return nil
}

func (h *Heap) InitializeByteOutput(reference Reference, capacity int32) error {
	if reference == 0 || capacity < 0 {
		return fmt.Errorf("invalid ByteArrayOutputStream capacity")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	entry.byteOutput = make([]byte, 0, capacity)
	return nil
}

func (h *Heap) WriteByteOutput(reference Reference, data []byte) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.byteOutput == nil {
		return fmt.Errorf("reference %d is not an initialized ByteArrayOutputStream", reference)
	}
	entry.byteOutput = append(entry.byteOutput, data...)
	return nil
}

func (h *Heap) ByteOutput(reference Reference) ([]byte, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.entries[reference]
	if entry == nil || entry.byteOutput == nil {
		return nil, fmt.Errorf("reference %d is not an initialized ByteArrayOutputStream", reference)
	}
	return append([]byte(nil), entry.byteOutput...), nil
}

func (h *Heap) vectorEntryLocked(reference Reference) (*heapEntry, error) {
	entry := h.entries[reference]
	if entry == nil || entry.vector == nil {
		return nil, fmt.Errorf("reference %d is not an initialized Vector", reference)
	}
	return entry, nil
}

func (h *Heap) VectorSize(reference Reference) (int32, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return 0, err
	}
	return int32(len(entry.vector)), nil
}

func (h *Heap) VectorElementAt(reference Reference, index int32) (Reference, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return 0, err
	}
	if index < 0 || int(index) >= len(entry.vector) {
		return 0, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "Vector index out of bounds"}
	}
	return entry.vector[index], nil
}

func (h *Heap) VectorAdd(reference, value Reference) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return false, err
	}
	entry.vector = append(entry.vector, value)
	return true, nil
}

func (h *Heap) VectorInsert(reference, value Reference, index int32) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return err
	}
	if index < 0 || int(index) > len(entry.vector) {
		return &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "Vector insert index out of bounds"}
	}
	entry.vector = append(entry.vector, 0)
	copy(entry.vector[index+1:], entry.vector[index:len(entry.vector)-1])
	entry.vector[index] = value
	return nil
}

func (h *Heap) VectorContains(reference, value Reference) (bool, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return false, err
	}
	for _, candidate := range entry.vector {
		if h.referencesEqualLocked(candidate, value) {
			return true, nil
		}
	}
	return false, nil
}

func (h *Heap) VectorIndexOf(reference, value Reference) (int32, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return -1, err
	}
	for index, candidate := range entry.vector {
		if h.referencesEqualLocked(candidate, value) {
			return int32(index), nil
		}
	}
	return -1, nil
}

func (h *Heap) VectorSnapshot(reference Reference) ([]Reference, error) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return nil, err
	}
	return append([]Reference(nil), entry.vector...), nil
}

func (h *Heap) referencesEqualLocked(left, right Reference) bool {
	if left == right {
		return true
	}
	if left == 0 || right == 0 {
		return false
	}
	leftEntry, rightEntry := h.entries[left], h.entries[right]
	if leftEntry == nil || rightEntry == nil || leftEntry.className != rightEntry.className {
		return false
	}
	if leftEntry.kind == heapString && rightEntry.kind == heapString {
		return leftEntry.text == rightEntry.text
	}
	if leftEntry.className == "java/lang/Integer" {
		key := FieldKey{Owner: "java/lang/Integer", Name: "value", Descriptor: "I"}
		leftValue, leftFound := leftEntry.fields[key]
		rightValue, rightFound := rightEntry.fields[key]
		return leftFound && rightFound && leftValue.raw == rightValue.raw
	}
	return false
}

func (h *Heap) VectorSetElementAt(reference, value Reference, index int32) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return err
	}
	if index < 0 || int(index) >= len(entry.vector) {
		return &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "Vector index out of bounds"}
	}
	entry.vector[index] = value
	return nil
}

func (h *Heap) VectorRemoveElementAt(reference Reference, index int32) (Reference, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return 0, err
	}
	if index < 0 || int(index) >= len(entry.vector) {
		return 0, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "Vector index out of bounds"}
	}
	value := entry.vector[index]
	copy(entry.vector[index:], entry.vector[index+1:])
	entry.vector = entry.vector[:len(entry.vector)-1]
	return value, nil
}

func (h *Heap) VectorRemoveElement(reference, value Reference) (bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return false, err
	}
	for index, candidate := range entry.vector {
		if candidate == value {
			copy(entry.vector[index:], entry.vector[index+1:])
			entry.vector = entry.vector[:len(entry.vector)-1]
			return true, nil
		}
	}
	return false, nil
}

func (h *Heap) VectorRemoveAll(reference Reference) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry, err := h.vectorEntryLocked(reference)
	if err != nil {
		return err
	}
	entry.vector = entry.vector[:0]
	return nil
}

func (h *Heap) RandomNextInt(reference Reference) (int32, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.randomSource == nil {
		return 0, fmt.Errorf("reference %d is not an initialized Random", reference)
	}
	return int32(uint32(entry.randomSource.Int63())), nil
}

func (h *Heap) RandomNextIntBounded(reference Reference, bound int32) (int32, error) {
	if bound <= 0 {
		return 0, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "bound must be positive"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.randomSource == nil {
		return 0, fmt.Errorf("reference %d is not an initialized Random", reference)
	}
	return entry.randomSource.Int31n(bound), nil
}

func (h *Heap) HashtableGet(table, key Reference) (Reference, error) {
	if table == 0 || key == 0 {
		return 0, &JavaException{ClassName: "java/lang/NullPointerException", Message: "Hashtable key is null"}
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.entries[table]
	if entry == nil || entry.hashtable == nil {
		return 0, fmt.Errorf("reference %d is not an initialized Hashtable", table)
	}
	resolved, err := h.hashtableKeyLocked(key)
	if err != nil {
		return 0, err
	}
	return entry.hashtable[resolved], nil
}

func (h *Heap) HashtablePut(table, key, value Reference) (Reference, error) {
	if table == 0 || key == 0 || value == 0 {
		return 0, &JavaException{ClassName: "java/lang/NullPointerException", Message: "Hashtable does not accept null keys or values"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[table]
	if entry == nil || entry.hashtable == nil {
		return 0, fmt.Errorf("reference %d is not an initialized Hashtable", table)
	}
	resolved, err := h.hashtableKeyLocked(key)
	if err != nil {
		return 0, err
	}
	previous := entry.hashtable[resolved]
	entry.hashtable[resolved] = value
	entry.hashtableKeys[resolved] = key
	return previous, nil
}

func (h *Heap) HashtableRemove(table, key Reference) (Reference, error) {
	if table == 0 || key == 0 {
		return 0, &JavaException{ClassName: "java/lang/NullPointerException", Message: "Hashtable key is null"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[table]
	if entry == nil || entry.hashtable == nil {
		return 0, fmt.Errorf("reference %d is not an initialized Hashtable", table)
	}
	resolved, err := h.hashtableKeyLocked(key)
	if err != nil {
		return 0, err
	}
	previous := entry.hashtable[resolved]
	delete(entry.hashtable, resolved)
	delete(entry.hashtableKeys, resolved)
	return previous, nil
}

func (h *Heap) hashtableKeyLocked(reference Reference) (hashtableKey, error) {
	entry := h.entries[reference]
	if entry == nil {
		return hashtableKey{}, fmt.Errorf("unknown reference %d", reference)
	}
	switch entry.className {
	case "java/lang/String":
		return hashtableKey{kind: "string", text: entry.text}, nil
	case "java/lang/Integer":
		value := entry.fields[FieldKey{Owner: "java/lang/Integer", Name: "value", Descriptor: "I"}]
		return hashtableKey{kind: "integer", value: int64(int32(value.raw))}, nil
	default:
		return hashtableKey{kind: "identity", value: int64(reference)}, nil
	}
}

func (h *Heap) AllocateInputStream(className string, data []byte) Reference {
	return h.allocate(&heapEntry{kind: heapInputStream, className: className, stream: append([]byte(nil), data...), fields: make(map[FieldKey]Value)})
}

func (h *Heap) InitializeInputStream(reference Reference, data []byte) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	entry.kind = heapInputStream
	entry.stream = append([]byte(nil), data...)
	entry.streamPosition = 0
	entry.streamMark = 0
	entry.streamClosed = false
	return nil
}

func (h *Heap) AllocateByteArray(value []byte) Reference {
	elements := make([]Value, len(value))
	for index, item := range value {
		elements[index] = IntValue(int32(int8(item)))
	}
	return h.allocate(&heapEntry{kind: heapArray, className: "[B", component: "B", elements: elements})
}

// AllocateArray creates a zero-initialized one-dimensional JVM array.
func (h *Heap) AllocateArray(component string, length int32) (Reference, error) {
	if length < 0 {
		return 0, fmt.Errorf("negative array length %d", length)
	}
	if length > 16<<20 {
		return 0, fmt.Errorf("array length %d exceeds safety limit", length)
	}
	componentType, next, err := parseType(component, 0, false)
	if err != nil || next != len(component) {
		return 0, fmt.Errorf("invalid array component %q", component)
	}
	kind, err := valueKindForType(componentType)
	if err != nil {
		return 0, err
	}
	elements := make([]Value, int(length))
	for index := range elements {
		elements[index] = defaultValue(kind)
	}
	return h.allocate(&heapEntry{kind: heapArray, className: "[" + component, component: component, elements: elements}), nil
}

func (h *Heap) allocate(entry *heapEntry) Reference {
	h.mu.Lock()
	defer h.mu.Unlock()
	reference := h.next
	h.next++
	h.entries[reference] = entry
	h.allocationsSinceCollection++
	return reference
}

func (h *Heap) ClassName(reference Reference) (string, error) {
	entry, err := h.entry(reference)
	if err != nil {
		return "", err
	}
	return entry.className, nil
}

func (h *Heap) String(reference Reference) (string, error) {
	entry, err := h.entry(reference)
	if err != nil {
		return "", err
	}
	if entry.kind != heapString {
		return "", fmt.Errorf("reference %d is %s, not String", reference, entry.className)
	}
	return entry.text, nil
}

func (h *Heap) RepresentedClass(reference Reference) (string, error) {
	entry, err := h.entry(reference)
	if err != nil {
		return "", err
	}
	if entry.kind != heapClass {
		return "", fmt.Errorf("reference %d is %s, not Class", reference, entry.className)
	}
	return entry.representedClass, nil
}

func (h *Heap) ByteArray(reference Reference) ([]byte, error) {
	entry, err := h.entry(reference)
	if err != nil {
		return nil, err
	}
	if entry.kind != heapArray || entry.component != "B" {
		return nil, fmt.Errorf("reference %d is %s, not byte[]", reference, entry.className)
	}
	result := make([]byte, len(entry.elements))
	for index, value := range entry.elements {
		result[index] = byte(int8(value.raw))
	}
	return result, nil
}

func (h *Heap) WriteByteArray(reference Reference, offset int32, data []byte) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapArray || entry.component != "B" {
		return fmt.Errorf("reference %d is not byte[]", reference)
	}
	if offset < 0 || int64(offset)+int64(len(data)) > int64(len(entry.elements)) {
		return fmt.Errorf("byte-array range %d..%d exceeds length %d", offset, int64(offset)+int64(len(data)), len(entry.elements))
	}
	for index, item := range data {
		entry.elements[int(offset)+index] = IntValue(int32(int8(item)))
	}
	return nil
}

func (h *Heap) ReadInputStream(reference Reference, destination []byte) (int, bool, error) {
	if reference == 0 {
		return 0, false, fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream {
		return 0, false, fmt.Errorf("reference %d is not InputStream", reference)
	}
	if entry.streamClosed {
		return 0, false, fmt.Errorf("input stream is closed")
	}
	if entry.streamPosition >= len(entry.stream) {
		return 0, true, nil
	}
	count := copy(destination, entry.stream[entry.streamPosition:])
	entry.streamPosition += count
	return count, false, nil
}

func (h *Heap) MarkInputStream(reference Reference) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream || entry.streamClosed {
		return fmt.Errorf("reference %d is not an open InputStream", reference)
	}
	entry.streamMark = entry.streamPosition
	return nil
}

func (h *Heap) ResetInputStream(reference Reference) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream || entry.streamClosed {
		return fmt.Errorf("reference %d is not an open InputStream", reference)
	}
	entry.streamPosition = entry.streamMark
	return nil
}

func (h *Heap) SkipInputStream(reference Reference, amount int64) (int64, error) {
	if reference == 0 {
		return 0, fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream || entry.streamClosed {
		return 0, fmt.Errorf("reference %d is not an open InputStream", reference)
	}
	if amount <= 0 {
		return 0, nil
	}
	remaining := int64(len(entry.stream) - entry.streamPosition)
	if amount > remaining {
		amount = remaining
	}
	entry.streamPosition += int(amount)
	return amount, nil
}

func (h *Heap) AvailableInputStream(reference Reference) (int32, error) {
	if reference == 0 {
		return 0, fmt.Errorf("null reference")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream || entry.streamClosed {
		return 0, fmt.Errorf("reference %d is not an open InputStream", reference)
	}
	return int32(len(entry.stream) - entry.streamPosition), nil
}

func (h *Heap) CloseInputStream(reference Reference) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream {
		return fmt.Errorf("reference %d is not InputStream", reference)
	}
	entry.streamClosed = true
	return nil
}

// RemainingInputStream returns and consumes all unread stream bytes.
func (h *Heap) RemainingInputStream(reference Reference) ([]byte, error) {
	if reference == 0 {
		return nil, fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapInputStream || entry.streamClosed {
		return nil, fmt.Errorf("reference %d is not an open InputStream", reference)
	}
	contents := append([]byte(nil), entry.stream[entry.streamPosition:]...)
	entry.streamPosition = len(entry.stream)
	return contents, nil
}

func (h *Heap) ArrayLength(reference Reference) (int32, error) {
	entry, err := h.entry(reference)
	if err != nil {
		return 0, err
	}
	if entry.kind != heapArray {
		return 0, fmt.Errorf("reference %d is not an array", reference)
	}
	return int32(len(entry.elements)), nil
}

func (h *Heap) ArrayLoad(reference Reference, index int32) (Value, string, error) {
	if reference == 0 {
		return Value{}, "", fmt.Errorf("null reference")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapArray {
		return Value{}, "", fmt.Errorf("reference %d is not an array", reference)
	}
	if index < 0 || int(index) >= len(entry.elements) {
		return Value{}, "", fmt.Errorf("array index %d out of bounds for length %d", index, len(entry.elements))
	}
	return entry.elements[index], entry.component, nil
}

func (h *Heap) ArrayStore(reference Reference, index int32, value Value) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil || entry.kind != heapArray {
		return fmt.Errorf("reference %d is not an array", reference)
	}
	if index < 0 || int(index) >= len(entry.elements) {
		return fmt.Errorf("array index %d out of bounds for length %d", index, len(entry.elements))
	}
	componentType, _, err := parseType(entry.component, 0, false)
	if err != nil {
		return err
	}
	kind, err := valueKindForType(componentType)
	if err != nil || value.kind != kind {
		return fmt.Errorf("cannot store %s in %s array", value.kind, entry.component)
	}
	switch entry.component {
	case "Z":
		value = IntValue(int32(value.raw) & 1)
	case "B":
		value = IntValue(int32(int8(value.raw)))
	case "C":
		value = IntValue(int32(uint16(value.raw)))
	case "S":
		value = IntValue(int32(int16(value.raw)))
	}
	entry.elements[index] = value
	return nil
}

// ArrayCopy copies a range with memmove semantics. Components must match; the
// assignability rules for covariant object arrays will be added with full type
// checking.
func (h *Heap) ArrayCopy(source Reference, sourcePosition int32, destination Reference, destinationPosition int32, length int32) error {
	if source == 0 || destination == 0 {
		return &JavaException{ClassName: "java/lang/NullPointerException", Message: "arraycopy received null"}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	sourceEntry := h.entries[source]
	destinationEntry := h.entries[destination]
	if sourceEntry == nil || destinationEntry == nil || sourceEntry.kind != heapArray || destinationEntry.kind != heapArray || sourceEntry.component != destinationEntry.component {
		return &JavaException{ClassName: "java/lang/ArrayStoreException", Message: "arraycopy requires compatible arrays"}
	}
	if sourcePosition < 0 || destinationPosition < 0 || length < 0 || int64(sourcePosition)+int64(length) > int64(len(sourceEntry.elements)) || int64(destinationPosition)+int64(length) > int64(len(destinationEntry.elements)) {
		return &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "arraycopy range is outside the array"}
	}
	copy(destinationEntry.elements[destinationPosition:destinationPosition+length], sourceEntry.elements[sourcePosition:sourcePosition+length])
	return nil
}

func (h *Heap) GetField(reference Reference, key FieldKey) (Value, bool, error) {
	if reference == 0 {
		return Value{}, false, fmt.Errorf("null reference")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.entries[reference]
	if entry == nil {
		return Value{}, false, fmt.Errorf("unknown reference %d", reference)
	}
	value, ok := entry.fields[key]
	return value, ok, nil
}

func (h *Heap) PutField(reference Reference, key FieldKey, value Value) error {
	if reference == 0 {
		return fmt.Errorf("null reference")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	entry := h.entries[reference]
	if entry == nil {
		return fmt.Errorf("unknown reference %d", reference)
	}
	if entry.kind == heapArray {
		return fmt.Errorf("array reference %d has no instance fields", reference)
	}
	entry.fields[key] = value
	return nil
}

func (h *Heap) entry(reference Reference) (*heapEntry, error) {
	if reference == 0 {
		return nil, fmt.Errorf("null reference")
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	entry := h.entries[reference]
	if entry == nil {
		return nil, fmt.Errorf("unknown reference %d", reference)
	}
	copy := *entry
	copy.elements = append([]Value(nil), entry.elements...)
	copy.stream = append([]byte(nil), entry.stream...)
	return &copy, nil
}

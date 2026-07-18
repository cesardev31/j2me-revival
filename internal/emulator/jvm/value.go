package jvm

import (
	"fmt"
	"math"
)

// ValueKind identifies the verifier-level category stored in a JVM slot.
type ValueKind uint8

const (
	ValueInvalid ValueKind = iota
	ValueInt
	ValueLong
	ValueFloat
	ValueDouble
	ValueReference
	valueTop
)

// Reference is a stable heap handle. Zero represents Java null.
type Reference uint64

// Value stores CLDC scalar values without host pointers, which keeps future
// save-state serialization deterministic.
type Value struct {
	kind ValueKind
	raw  int64
}

func IntValue(value int32) Value  { return Value{kind: ValueInt, raw: int64(value)} }
func LongValue(value int64) Value { return Value{kind: ValueLong, raw: value} }
func FloatValue(value float32) Value {
	return Value{kind: ValueFloat, raw: int64(math.Float32bits(value))}
}
func DoubleValue(value float64) Value {
	return Value{kind: ValueDouble, raw: int64(math.Float64bits(value))}
}
func ReferenceValue(value Reference) Value { return Value{kind: ValueReference, raw: int64(value)} }

func (v Value) Kind() ValueKind { return v.kind }

func (v Value) Int32() (int32, error) {
	if v.kind != ValueInt {
		return 0, fmt.Errorf("value kind is %s, want int", v.kind)
	}
	return int32(v.raw), nil
}

func (v Value) Int64() (int64, error) {
	if v.kind != ValueLong {
		return 0, fmt.Errorf("value kind is %s, want long", v.kind)
	}
	return v.raw, nil
}

func (v Value) Float32() (float32, error) {
	if v.kind != ValueFloat {
		return 0, fmt.Errorf("value kind is %s, want float", v.kind)
	}
	return math.Float32frombits(uint32(v.raw)), nil
}

func (v Value) Float64() (float64, error) {
	if v.kind != ValueDouble {
		return 0, fmt.Errorf("value kind is %s, want double", v.kind)
	}
	return math.Float64frombits(uint64(v.raw)), nil
}

func (v Value) Reference() (Reference, error) {
	if v.kind != ValueReference {
		return 0, fmt.Errorf("value kind is %s, want reference", v.kind)
	}
	return Reference(v.raw), nil
}

func (v Value) width() uint16 {
	if v.kind == ValueLong || v.kind == ValueDouble {
		return 2
	}
	return 1
}

func (k ValueKind) String() string {
	switch k {
	case ValueInvalid:
		return "invalid"
	case ValueInt:
		return "int"
	case ValueLong:
		return "long"
	case ValueFloat:
		return "float"
	case ValueDouble:
		return "double"
	case ValueReference:
		return "reference"
	case valueTop:
		return "top"
	default:
		return fmt.Sprintf("kind(%d)", k)
	}
}

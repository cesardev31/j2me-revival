package jvm

import "fmt"

// TypeKind is a JVM field or method type category.
type TypeKind uint8

const (
	TypeVoid TypeKind = iota
	TypeInt
	TypeLong
	TypeFloat
	TypeDouble
	TypeReference
)

// JVMType retains the original descriptor and normalized execution category.
type JVMType struct {
	Kind       TypeKind
	Descriptor string
	ClassName  string
}

func (t JVMType) slotWidth() uint16 {
	if t.Kind == TypeLong || t.Kind == TypeDouble {
		return 2
	}
	if t.Kind == TypeVoid {
		return 0
	}
	return 1
}

// MethodDescriptor is a parsed JVM method signature.
type MethodDescriptor struct {
	Parameters []JVMType
	Return     JVMType
}

// ParseMethodDescriptor validates and parses a complete method descriptor.
func ParseMethodDescriptor(descriptor string) (MethodDescriptor, error) {
	if len(descriptor) < 3 || descriptor[0] != '(' {
		return MethodDescriptor{}, fmt.Errorf("invalid method descriptor %q", descriptor)
	}
	result := MethodDescriptor{}
	index := 1
	for index < len(descriptor) && descriptor[index] != ')' {
		parameter, next, err := parseType(descriptor, index, false)
		if err != nil {
			return MethodDescriptor{}, fmt.Errorf("parameter at byte %d: %w", index, err)
		}
		result.Parameters = append(result.Parameters, parameter)
		index = next
	}
	if index >= len(descriptor) || descriptor[index] != ')' {
		return MethodDescriptor{}, fmt.Errorf("method descriptor %q has no closing parenthesis", descriptor)
	}
	returnType, next, err := parseType(descriptor, index+1, true)
	if err != nil {
		return MethodDescriptor{}, fmt.Errorf("return type: %w", err)
	}
	if next != len(descriptor) {
		return MethodDescriptor{}, fmt.Errorf("method descriptor %q has trailing data", descriptor)
	}
	result.Return = returnType
	return result, nil
}

func parseType(descriptor string, index int, allowVoid bool) (JVMType, int, error) {
	if index >= len(descriptor) {
		return JVMType{}, index, fmt.Errorf("missing type")
	}
	start := index
	switch descriptor[index] {
	case 'V':
		if !allowVoid {
			return JVMType{}, index, fmt.Errorf("void is not valid here")
		}
		return JVMType{Kind: TypeVoid, Descriptor: "V"}, index + 1, nil
	case 'Z', 'B', 'C', 'S', 'I':
		return JVMType{Kind: TypeInt, Descriptor: descriptor[index : index+1]}, index + 1, nil
	case 'J':
		return JVMType{Kind: TypeLong, Descriptor: "J"}, index + 1, nil
	case 'F':
		return JVMType{Kind: TypeFloat, Descriptor: "F"}, index + 1, nil
	case 'D':
		return JVMType{Kind: TypeDouble, Descriptor: "D"}, index + 1, nil
	case 'L':
		for index++; index < len(descriptor) && descriptor[index] != ';'; index++ {
		}
		if index >= len(descriptor) || index == start+1 {
			return JVMType{}, index, fmt.Errorf("unterminated object type")
		}
		return JVMType{Kind: TypeReference, Descriptor: descriptor[start : index+1], ClassName: descriptor[start+1 : index]}, index + 1, nil
	case '[':
		for index < len(descriptor) && descriptor[index] == '[' {
			index++
		}
		component, next, err := parseType(descriptor, index, false)
		if err != nil || component.Kind == TypeVoid {
			return JVMType{}, index, fmt.Errorf("invalid array component")
		}
		return JVMType{Kind: TypeReference, Descriptor: descriptor[start:next]}, next, nil
	default:
		return JVMType{}, index, fmt.Errorf("unknown type code %q", descriptor[index])
	}
}

func valueKindForType(valueType JVMType) (ValueKind, error) {
	switch valueType.Kind {
	case TypeInt:
		return ValueInt, nil
	case TypeLong:
		return ValueLong, nil
	case TypeFloat:
		return ValueFloat, nil
	case TypeDouble:
		return ValueDouble, nil
	case TypeReference:
		return ValueReference, nil
	default:
		return ValueInvalid, fmt.Errorf("type %q is not supported by the CLDC interpreter", valueType.Descriptor)
	}
}

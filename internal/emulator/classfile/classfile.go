// Package classfile parses JVM class files into an execution-oriented model.
package classfile

import "fmt"

// Class is the structural representation consumed by the future classloader.
type Class struct {
	MinorVersion uint16
	MajorVersion uint16
	AccessFlags  uint16
	Name         string
	SuperName    string
	Interfaces   []string
	Fields       []Member
	Methods      []Member
	Pool         ConstantPool
}

// FindMethod resolves a declared method by its JVM name and descriptor.
func (c *Class) FindMethod(name, descriptor string) (*Member, bool) {
	for index := range c.Methods {
		method := &c.Methods[index]
		if method.Name == name && method.Descriptor == descriptor {
			return method, true
		}
	}
	return nil, false
}

// FindField resolves a field declared directly by this class.
func (c *Class) FindField(name, descriptor string) (*Member, bool) {
	for index := range c.Fields {
		field := &c.Fields[index]
		if field.Name == name && field.Descriptor == descriptor {
			return field, true
		}
	}
	return nil, false
}

// Member describes a field or method. Code is nil for fields and abstract or
// native methods.
type Member struct {
	AccessFlags uint16
	Name        string
	Descriptor  string
	Code        *Code
}

// Code contains the bytecode and frame sizes declared by a Code attribute.
type Code struct {
	MaxStack   uint16
	MaxLocals  uint16
	Bytecode   []byte
	Exceptions []ExceptionHandler
}

// ExceptionHandler is an entry in a method's exception table.
type ExceptionHandler struct {
	StartPC   uint16
	EndPC     uint16
	HandlerPC uint16
	CatchType uint16
}

// Tag identifies a constant-pool entry kind.
type Tag uint8

const (
	ConstantUTF8               Tag = 1
	ConstantInteger            Tag = 3
	ConstantFloat              Tag = 4
	ConstantLong               Tag = 5
	ConstantDouble             Tag = 6
	ConstantClass              Tag = 7
	ConstantString             Tag = 8
	ConstantFieldRef           Tag = 9
	ConstantMethodRef          Tag = 10
	ConstantInterfaceMethodRef Tag = 11
	ConstantNameAndType        Tag = 12
)

// Constant retains decoded indices and scalar data without using interface{}.
type Constant struct {
	Tag    Tag
	Text   string
	First  uint16
	Second uint16
	Bits   uint64
}

// ConstantPool is indexed exactly like the class file; slot zero is unused.
type ConstantPool []Constant

// MemberReference is a resolved field or method reference.
type MemberReference struct {
	ClassName  string
	Name       string
	Descriptor string
	Tag        Tag
}

// UTF8 resolves a CONSTANT_Utf8 entry.
func (p ConstantPool) UTF8(index uint16) (string, bool) {
	if int(index) >= len(p) || p[index].Tag != ConstantUTF8 {
		return "", false
	}
	return p[index].Text, true
}

// ClassName resolves the binary name referenced by a CONSTANT_Class entry.
func (p ConstantPool) ClassName(index uint16) (string, bool) {
	if int(index) >= len(p) || p[index].Tag != ConstantClass {
		return "", false
	}
	return p.UTF8(p[index].First)
}

// Entry returns a checked constant-pool entry.
func (p ConstantPool) Entry(index uint16) (Constant, error) {
	if index == 0 || int(index) >= len(p) || p[index].Tag == 0 {
		return Constant{}, fmt.Errorf("invalid constant pool index %d", index)
	}
	return p[index], nil
}

// MemberReference resolves a field, method, or interface-method reference.
func (p ConstantPool) MemberReference(index uint16) (MemberReference, error) {
	entry, err := p.Entry(index)
	if err != nil {
		return MemberReference{}, err
	}
	if entry.Tag != ConstantFieldRef && entry.Tag != ConstantMethodRef && entry.Tag != ConstantInterfaceMethodRef {
		return MemberReference{}, fmt.Errorf("constant %d is not a member reference", index)
	}
	className, ok := p.ClassName(entry.First)
	if !ok {
		return MemberReference{}, fmt.Errorf("constant %d has invalid class index %d", index, entry.First)
	}
	nameAndType, err := p.Entry(entry.Second)
	if err != nil || nameAndType.Tag != ConstantNameAndType {
		return MemberReference{}, fmt.Errorf("constant %d has invalid name-and-type index %d", index, entry.Second)
	}
	name, nameOK := p.UTF8(nameAndType.First)
	descriptor, descriptorOK := p.UTF8(nameAndType.Second)
	if !nameOK || !descriptorOK {
		return MemberReference{}, fmt.Errorf("constant %d has invalid member name or descriptor", index)
	}
	return MemberReference{ClassName: className, Name: name, Descriptor: descriptor, Tag: entry.Tag}, nil
}

// Dependencies returns unique class names referenced by this class file.
func (p ConstantPool) Dependencies() []string {
	seen := make(map[string]struct{})
	result := make([]string, 0)
	for index := 1; index < len(p); index++ {
		if p[index].Tag != ConstantClass {
			continue
		}
		name, ok := p.ClassName(uint16(index))
		if !ok {
			continue
		}
		if _, exists := seen[name]; exists {
			continue
		}
		seen[name] = struct{}{}
		result = append(result, name)
	}
	return result
}

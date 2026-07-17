package classfile

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
)

const (
	classMagic   = 0xcafebabe
	maxClassSize = 8 << 20
	maxPoolItems = 65535
)

// Parse reads one class file without loading or executing it.
func Parse(source io.Reader) (*Class, error) {
	contents, err := io.ReadAll(io.LimitReader(source, maxClassSize+1))
	if err != nil {
		return nil, fmt.Errorf("read class: %w", err)
	}
	if len(contents) > maxClassSize {
		return nil, fmt.Errorf("class exceeds %d bytes", maxClassSize)
	}
	decoder := &classDecoder{reader: bytes.NewReader(contents)}
	return decoder.decode()
}

type classDecoder struct{ reader *bytes.Reader }

func (d *classDecoder) decode() (*Class, error) {
	magic, err := d.u4()
	if err != nil || magic != classMagic {
		return nil, fmt.Errorf("invalid class magic: %08x", magic)
	}
	minor, err := d.u2()
	if err != nil {
		return nil, fmt.Errorf("read minor version: %w", err)
	}
	major, err := d.u2()
	if err != nil {
		return nil, fmt.Errorf("read major version: %w", err)
	}
	pool, err := d.constantPool()
	if err != nil {
		return nil, err
	}
	flags, err := d.u2()
	if err != nil {
		return nil, fmt.Errorf("read access flags: %w", err)
	}
	thisIndex, err := d.u2()
	if err != nil {
		return nil, fmt.Errorf("read this class: %w", err)
	}
	superIndex, err := d.u2()
	if err != nil {
		return nil, fmt.Errorf("read super class: %w", err)
	}
	name, ok := pool.ClassName(thisIndex)
	if !ok {
		return nil, fmt.Errorf("invalid this_class index %d", thisIndex)
	}
	superName := ""
	if superIndex != 0 {
		var found bool
		superName, found = pool.ClassName(superIndex)
		if !found {
			return nil, fmt.Errorf("invalid super_class index %d", superIndex)
		}
	}
	interfaces, err := d.interfaces(pool)
	if err != nil {
		return nil, err
	}
	fields, err := d.members(pool)
	if err != nil {
		return nil, fmt.Errorf("read fields: %w", err)
	}
	methods, err := d.members(pool)
	if err != nil {
		return nil, fmt.Errorf("read methods: %w", err)
	}
	if err := d.skipAttributes(pool); err != nil {
		return nil, fmt.Errorf("read class attributes: %w", err)
	}
	if d.reader.Len() != 0 {
		return nil, fmt.Errorf("class contains %d trailing bytes", d.reader.Len())
	}
	return &Class{MinorVersion: minor, MajorVersion: major, AccessFlags: flags, Name: name, SuperName: superName, Interfaces: interfaces, Fields: fields, Methods: methods, Pool: pool}, nil
}

func (d *classDecoder) constantPool() (ConstantPool, error) {
	count, err := d.u2()
	if err != nil || count == 0 || count > maxPoolItems {
		return nil, fmt.Errorf("invalid constant pool count %d", count)
	}
	pool := make(ConstantPool, count)
	for index := uint16(1); index < count; index++ {
		tagByte, err := d.u1()
		if err != nil {
			return nil, fmt.Errorf("read constant %d tag: %w", index, err)
		}
		entry := Constant{Tag: Tag(tagByte)}
		switch entry.Tag {
		case ConstantUTF8:
			length, err := d.u2()
			if err != nil {
				return nil, fmt.Errorf("read UTF8 constant %d length: %w", index, err)
			}
			data := make([]byte, length)
			if _, err := io.ReadFull(d.reader, data); err != nil {
				return nil, fmt.Errorf("read UTF8 constant %d: %w", index, err)
			}
			entry.Text = string(data)
		case ConstantInteger, ConstantFloat:
			value, err := d.u4()
			if err != nil {
				return nil, fmt.Errorf("read scalar constant %d: %w", index, err)
			}
			entry.Bits = uint64(value)
		case ConstantLong, ConstantDouble:
			high, highErr := d.u4()
			low, lowErr := d.u4()
			if highErr != nil || lowErr != nil || index+1 >= count {
				return nil, fmt.Errorf("read wide constant %d", index)
			}
			entry.Bits = uint64(high)<<32 | uint64(low)
			pool[index] = entry
			index++ // Wide constants reserve the following slot.
			continue
		case ConstantClass, ConstantString:
			entry.First, err = d.u2()
		case ConstantFieldRef, ConstantMethodRef, ConstantInterfaceMethodRef, ConstantNameAndType:
			entry.First, err = d.u2()
			if err == nil {
				entry.Second, err = d.u2()
			}
		default:
			return nil, fmt.Errorf("unsupported constant tag %d at index %d", entry.Tag, index)
		}
		if err != nil {
			return nil, fmt.Errorf("read constant %d: %w", index, err)
		}
		pool[index] = entry
	}
	return pool, nil
}

func (d *classDecoder) interfaces(pool ConstantPool) ([]string, error) {
	count, err := d.u2()
	if err != nil {
		return nil, fmt.Errorf("read interfaces count: %w", err)
	}
	result := make([]string, count)
	for index := range result {
		classIndex, err := d.u2()
		if err != nil {
			return nil, fmt.Errorf("read interface %d: %w", index, err)
		}
		name, ok := pool.ClassName(classIndex)
		if !ok {
			return nil, fmt.Errorf("invalid interface class index %d", classIndex)
		}
		result[index] = name
	}
	return result, nil
}

func (d *classDecoder) members(pool ConstantPool) ([]Member, error) {
	count, err := d.u2()
	if err != nil {
		return nil, err
	}
	result := make([]Member, count)
	for index := range result {
		flags, err := d.u2()
		if err != nil {
			return nil, err
		}
		nameIndex, err := d.u2()
		if err != nil {
			return nil, err
		}
		descriptorIndex, err := d.u2()
		if err != nil {
			return nil, err
		}
		name, nameOK := pool.UTF8(nameIndex)
		descriptor, descriptorOK := pool.UTF8(descriptorIndex)
		if !nameOK || !descriptorOK {
			return nil, fmt.Errorf("invalid member name or descriptor index")
		}
		member := Member{AccessFlags: flags, Name: name, Descriptor: descriptor}
		attributes, err := d.u2()
		if err != nil {
			return nil, err
		}
		for attribute := uint16(0); attribute < attributes; attribute++ {
			attributeName, data, err := d.attribute(pool)
			if err != nil {
				return nil, err
			}
			if attributeName == "Code" {
				if member.Code != nil {
					return nil, fmt.Errorf("duplicate Code attribute")
				}
				member.Code, err = decodeCode(data, pool)
				if err != nil {
					return nil, fmt.Errorf("decode %s%s: %w", name, descriptor, err)
				}
			}
		}
		result[index] = member
	}
	return result, nil
}

func decodeCode(data []byte, pool ConstantPool) (*Code, error) {
	d := &classDecoder{reader: bytes.NewReader(data)}
	maxStack, err := d.u2()
	if err != nil {
		return nil, err
	}
	maxLocals, err := d.u2()
	if err != nil {
		return nil, err
	}
	length, err := d.u4()
	if err != nil || uint64(length) > uint64(d.reader.Len()) {
		return nil, fmt.Errorf("invalid bytecode length %d", length)
	}
	bytecode := make([]byte, length)
	if _, err := io.ReadFull(d.reader, bytecode); err != nil {
		return nil, err
	}
	exceptionCount, err := d.u2()
	if err != nil {
		return nil, err
	}
	exceptions := make([]ExceptionHandler, exceptionCount)
	for index := range exceptions {
		exceptions[index].StartPC, err = d.u2()
		if err == nil {
			exceptions[index].EndPC, err = d.u2()
		}
		if err == nil {
			exceptions[index].HandlerPC, err = d.u2()
		}
		if err == nil {
			exceptions[index].CatchType, err = d.u2()
		}
		if err != nil {
			return nil, err
		}
	}
	if err := d.skipAttributes(pool); err != nil {
		return nil, err
	}
	if d.reader.Len() != 0 {
		return nil, fmt.Errorf("Code attribute contains trailing bytes")
	}
	return &Code{MaxStack: maxStack, MaxLocals: maxLocals, Bytecode: bytecode, Exceptions: exceptions}, nil
}

func (d *classDecoder) skipAttributes(pool ConstantPool) error {
	count, err := d.u2()
	if err != nil {
		return err
	}
	for index := uint16(0); index < count; index++ {
		if _, _, err := d.attribute(pool); err != nil {
			return err
		}
	}
	return nil
}

func (d *classDecoder) attribute(pool ConstantPool) (string, []byte, error) {
	nameIndex, err := d.u2()
	if err != nil {
		return "", nil, err
	}
	name, ok := pool.UTF8(nameIndex)
	if !ok {
		return "", nil, fmt.Errorf("invalid attribute name index %d", nameIndex)
	}
	length, err := d.u4()
	if err != nil || uint64(length) > uint64(d.reader.Len()) {
		return "", nil, fmt.Errorf("invalid attribute %q length %d", name, length)
	}
	data := make([]byte, length)
	_, err = io.ReadFull(d.reader, data)
	return name, data, err
}

func (d *classDecoder) u1() (uint8, error) {
	value, err := d.reader.ReadByte()
	return value, err
}

func (d *classDecoder) u2() (uint16, error) {
	var value uint16
	err := binary.Read(d.reader, binary.BigEndian, &value)
	return value, err
}

func (d *classDecoder) u4() (uint32, error) {
	var value uint32
	err := binary.Read(d.reader, binary.BigEndian, &value)
	return value, err
}

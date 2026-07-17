package classfile

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestParseMinimalClassWithCode(t *testing.T) {
	classBytes := minimalClass(t)
	class, err := Parse(bytes.NewReader(classBytes))
	if err != nil {
		t.Fatalf("Parse returned an error: %v", err)
	}
	if class.Name != "Test" || class.SuperName != "java/lang/Object" {
		t.Fatalf("unexpected class identity: %s extends %s", class.Name, class.SuperName)
	}
	if class.MajorVersion != 45 || class.MinorVersion != 3 {
		t.Fatalf("version = %d.%d, want 45.3", class.MajorVersion, class.MinorVersion)
	}
	constructor, found := class.FindMethod("<init>", "()V")
	if !found || constructor.Code == nil {
		t.Fatal("constructor Code attribute was not parsed")
	}
	if got := constructor.Code.Bytecode; len(got) != 1 || got[0] != 0xb1 {
		t.Fatalf("bytecode = %x, want return opcode", got)
	}
}

func TestParseRejectsInvalidMagic(t *testing.T) {
	if _, err := Parse(bytes.NewReader([]byte("not a class"))); err == nil {
		t.Fatal("expected invalid magic to fail")
	}
}

func TestConstantPoolResolvesMemberReference(t *testing.T) {
	pool := ConstantPool{
		{},
		{Tag: ConstantUTF8, Text: "java/lang/Object"}, // #1
		{Tag: ConstantClass, First: 1},                // #2
		{Tag: ConstantUTF8, Text: "<init>"},           // #3
		{Tag: ConstantUTF8, Text: "()V"},              // #4
		{Tag: ConstantNameAndType, First: 3, Second: 4},
		{Tag: ConstantMethodRef, First: 2, Second: 5},
	}
	reference, err := pool.MemberReference(6)
	if err != nil {
		t.Fatalf("MemberReference returned an error: %v", err)
	}
	if reference.ClassName != "java/lang/Object" || reference.Name != "<init>" || reference.Descriptor != "()V" {
		t.Fatalf("unexpected reference: %+v", reference)
	}
}

func minimalClass(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	write := func(value any) {
		t.Helper()
		if err := binary.Write(&output, binary.BigEndian, value); err != nil {
			t.Fatalf("write class fixture: %v", err)
		}
	}
	utf8Entry := func(value string) {
		write(uint8(ConstantUTF8))
		write(uint16(len(value)))
		output.WriteString(value)
	}

	write(uint32(classMagic))
	write(uint16(3))
	write(uint16(45))
	write(uint16(8))
	utf8Entry("Test")           // #1
	write(uint8(ConstantClass)) // #2
	write(uint16(1))
	utf8Entry("java/lang/Object") // #3
	write(uint8(ConstantClass))   // #4
	write(uint16(3))
	utf8Entry("<init>") // #5
	utf8Entry("()V")    // #6
	utf8Entry("Code")   // #7

	write(uint16(0x0021)) // access flags
	write(uint16(2))      // this class
	write(uint16(4))      // super class
	write(uint16(0))      // interfaces
	write(uint16(0))      // fields
	write(uint16(1))      // methods
	write(uint16(0x0001)) // method access
	write(uint16(5))      // <init>
	write(uint16(6))      // ()V
	write(uint16(1))      // attributes
	write(uint16(7))      // Code
	write(uint32(13))     // Code attribute length
	write(uint16(1))      // max stack
	write(uint16(1))      // max locals
	write(uint32(1))      // bytecode length
	write(uint8(0xb1))    // return
	write(uint16(0))      // exception table
	write(uint16(0))      // code attributes
	write(uint16(0))      // class attributes
	return output.Bytes()
}

package bytecode

import "testing"

func TestDecodeAllConstructorSequence(t *testing.T) {
	code := []byte{0x2a, 0xb7, 0x00, 0x0b, 0x2a, 0x12, 0x19, 0xb6, 0x00, 0x13, 0xb1}
	instructions, err := DecodeAll(code)
	if err != nil {
		t.Fatalf("DecodeAll returned an error: %v", err)
	}
	want := []string{"aload_0", "invokespecial", "aload_0", "ldc", "invokevirtual", "return"}
	if len(instructions) != len(want) {
		t.Fatalf("decoded %d instructions, want %d", len(instructions), len(want))
	}
	for index, name := range want {
		if instructions[index].Mnemonic != name {
			t.Fatalf("instruction %d = %s, want %s", index, instructions[index].Mnemonic, name)
		}
	}
}

func TestDecodeAlignedTableSwitch(t *testing.T) {
	code := []byte{
		0xaa, 0, 0, 0, // opcode and padding
		0, 0, 0, 20, // default
		0, 0, 0, 0, // low
		0, 0, 0, 1, // high
		0, 0, 0, 4, // case 0
		0, 0, 0, 8, // case 1
	}
	instruction, err := (StandardDecoder{}).Decode(code, 0)
	if err != nil {
		t.Fatalf("Decode returned an error: %v", err)
	}
	if instruction.Mnemonic != "tableswitch" || instruction.Size() != uint32(len(code)) {
		t.Fatalf("decoded %+v, want one %d-byte tableswitch", instruction, len(code))
	}
}

func TestDecodeRejectsTruncatedInstruction(t *testing.T) {
	if _, err := DecodeAll([]byte{0xb6, 0x00}); err == nil {
		t.Fatal("expected truncated invokevirtual to fail")
	}
}

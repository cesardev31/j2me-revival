package jvm

import "testing"

func TestParseMethodDescriptor(t *testing.T) {
	descriptor, err := ParseMethodDescriptor("([BILjava/lang/String;J)Ljava/lang/Object;")
	if err != nil {
		t.Fatalf("ParseMethodDescriptor returned an error: %v", err)
	}
	if len(descriptor.Parameters) != 4 || descriptor.Parameters[0].Descriptor != "[B" || descriptor.Parameters[3].Kind != TypeLong {
		t.Fatalf("unexpected parameters: %+v", descriptor.Parameters)
	}
	if descriptor.Return.Kind != TypeReference || descriptor.Return.ClassName != "java/lang/Object" {
		t.Fatalf("unexpected return type: %+v", descriptor.Return)
	}
}

func TestParseMethodDescriptorRejectsMalformedInput(t *testing.T) {
	for _, malformed := range []string{"", "I)V", "(V)V", "(Ljava/lang/String)V", "()VX"} {
		if _, err := ParseMethodDescriptor(malformed); err == nil {
			t.Fatalf("expected %q to fail", malformed)
		}
	}
}

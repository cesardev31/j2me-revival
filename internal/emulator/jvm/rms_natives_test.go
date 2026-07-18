package jvm

import (
	"errors"
	"testing"
)

func TestRecordSliceAcceptsNullForEmptyRecord(t *testing.T) {
	machine := NewMachine(nil, NewHeap(), nil)
	data, err := recordSlice(machine, []Value{ReferenceValue(0), IntValue(0), IntValue(0)})
	if err != nil {
		t.Fatal(err)
	}
	if len(data) != 0 {
		t.Fatalf("empty record has %d bytes", len(data))
	}
}

func TestRecordSliceRejectsNullForNonEmptyRecord(t *testing.T) {
	machine := NewMachine(nil, NewHeap(), nil)
	_, err := recordSlice(machine, []Value{ReferenceValue(0), IntValue(0), IntValue(1)})
	var exception *JavaException
	if !errors.As(err, &exception) || exception.ClassName != "java/lang/NullPointerException" {
		t.Fatalf("error = %v, want NullPointerException", err)
	}
}

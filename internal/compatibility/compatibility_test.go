package compatibility

import (
	"testing"

	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
	"github.com/j2me-revival/j2me-revival/internal/emulator/jvm"
)

func TestCollectHostMethodsAndCatalogCoverage(t *testing.T) {
	pool := classfile.ConstantPool{
		{},
		{Tag: classfile.ConstantUTF8, Text: "javax/microedition/lcdui/Font"},
		{Tag: classfile.ConstantClass, First: 1},
		{Tag: classfile.ConstantUTF8, Text: "getBaselinePosition"},
		{Tag: classfile.ConstantUTF8, Text: "()I"},
		{Tag: classfile.ConstantNameAndType, First: 3, Second: 4},
		{Tag: classfile.ConstantMethodRef, First: 2, Second: 5},
	}
	uses := make(map[jvm.MethodKey]map[string]struct{})
	collectHostMethods(&classfile.Class{Name: "Game", Pool: pool}, uses)
	key := jvm.MethodKey{ClassName: "javax/microedition/lcdui/Font", Name: "getBaselinePosition", Descriptor: "()I"}
	if _, found := uses[key]; !found {
		t.Fatalf("host method %v was not collected", key)
	}
	registry, err := compatibilityRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if !registry.Supports(key) {
		t.Fatalf("catalog does not support %v", key)
	}
}

package jvm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"

	"github.com/j2me-revival/j2me-revival/internal/resources"
)

// RegisterResourceNatives connects Java resource streams to an injected,
// UI-independent provider such as a user JAR.
func RegisterResourceNatives(registry *NativeRegistry, provider resources.Provider) error {
	if registry == nil || provider == nil {
		return fmt.Errorf("native registry and resource provider are required")
	}
	registrations := map[MethodKey]NativeMethod{
		{"java/lang/Class", "getResourceAsStream", "(Ljava/lang/String;)Ljava/io/InputStream;"}: resourceAsStream(provider),
		{"java/io/InputStream", "read", "()I"}:                                                  inputStreamReadOne,
		{"java/io/InputStream", "read", "([B)I"}:                                                inputStreamReadArray,
		{"java/io/InputStream", "read", "([BII)I"}:                                              inputStreamReadRange,
		{"java/io/InputStream", "skip", "(J)J"}:                                                 inputStreamSkip,
		{"java/io/InputStream", "close", "()V"}:                                                 inputStreamClose,
		{"java/io/ByteArrayInputStream", "<init>", "([B)V"}:                                     byteArrayInputStreamInit,
	}
	for key, method := range registrations {
		if err := registry.Register(key, method); err != nil {
			return err
		}
	}
	return nil
}

func resourceAsStream(provider resources.Provider) NativeMethod {
	return func(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		className, err := machine.Heap.RepresentedClass(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		pathReference, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		requested, err := machine.Heap.String(pathReference)
		if err != nil {
			return NativeResult{}, err
		}
		resourceName, err := resolveClassResource(className, requested)
		if err != nil {
			return NativeResult{}, err
		}
		reader, err := provider.Open(ctx, resourceName)
		if errors.Is(err, fs.ErrNotExist) {
			return NativeResult{Value: ReferenceValue(0), HasValue: true}, nil
		}
		if err != nil {
			return NativeResult{}, err
		}
		defer reader.Close()
		contents, err := io.ReadAll(reader)
		if err != nil {
			return NativeResult{}, err
		}
		reference := machine.Heap.AllocateInputStream("java/io/InputStream", contents)
		return NativeResult{Value: ReferenceValue(reference), HasValue: true}, nil
	}
}

func resolveClassResource(className, requested string) (string, error) {
	if requested == "" {
		return "", fmt.Errorf("resource path is empty")
	}
	var resourceName string
	if strings.HasPrefix(requested, "/") {
		resourceName = strings.TrimPrefix(requested, "/")
	} else {
		packageName := path.Dir(className)
		if packageName == "." {
			packageName = ""
		}
		resourceName = path.Join(packageName, requested)
	}
	cleaned := path.Clean(resourceName)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid resource path %q", requested)
	}
	return cleaned, nil
}

func inputStreamReadOne(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	buffer := make([]byte, 1)
	count, eof, err := machine.Heap.ReadInputStream(receiver, buffer)
	if err != nil {
		return NativeResult{}, err
	}
	if eof || count == 0 {
		return NativeResult{Value: IntValue(-1), HasValue: true}, nil
	}
	return NativeResult{Value: IntValue(int32(buffer[0])), HasValue: true}, nil
}

func inputStreamReadArray(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	array, err := arguments[0].Reference()
	if err != nil {
		return NativeResult{}, err
	}
	length, err := machine.Heap.ArrayLength(array)
	if err != nil {
		return NativeResult{}, err
	}
	return readInputStreamRange(ctx, machine, receiver, array, 0, length)
}

func inputStreamReadRange(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	array, err := arguments[0].Reference()
	if err != nil {
		return NativeResult{}, err
	}
	offset, err := arguments[1].Int32()
	if err != nil {
		return NativeResult{}, err
	}
	length, err := arguments[2].Int32()
	if err != nil {
		return NativeResult{}, err
	}
	return readInputStreamRange(ctx, machine, receiver, array, offset, length)
}

func readInputStreamRange(_ context.Context, machine *Machine, receiver, array Reference, offset, length int32) (NativeResult, error) {
	arrayLength, err := machine.Heap.ArrayLength(array)
	if err != nil {
		return NativeResult{}, err
	}
	if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(arrayLength) {
		return NativeResult{}, fmt.Errorf("invalid byte-array range offset=%d length=%d capacity=%d", offset, length, arrayLength)
	}
	if length == 0 {
		return NativeResult{Value: IntValue(0), HasValue: true}, nil
	}
	buffer := make([]byte, int(length))
	count, eof, err := machine.Heap.ReadInputStream(receiver, buffer)
	if err != nil {
		return NativeResult{}, err
	}
	if eof {
		return NativeResult{Value: IntValue(-1), HasValue: true}, nil
	}
	if err := machine.Heap.WriteByteArray(array, offset, buffer[:count]); err != nil {
		return NativeResult{}, err
	}
	return NativeResult{Value: IntValue(int32(count)), HasValue: true}, nil
}

func inputStreamSkip(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	amount, err := arguments[0].Int64()
	if err != nil {
		return NativeResult{}, err
	}
	skipped, err := machine.Heap.SkipInputStream(receiver, amount)
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{Value: LongValue(skipped), HasValue: true}, nil
}

func inputStreamClose(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	return NativeResult{}, machine.Heap.CloseInputStream(receiver)
}

func byteArrayInputStreamInit(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	array, err := arguments[0].Reference()
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := machine.Heap.ByteArray(array)
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{}, machine.Heap.InitializeInputStream(receiver, contents)
}

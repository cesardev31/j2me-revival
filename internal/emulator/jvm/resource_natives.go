package jvm

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path"
	"strings"
	"unicode/utf16"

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
		{"java/io/InputStream", "mark", "(I)V"}:                                                 inputStreamMark,
		{"java/io/InputStream", "reset", "()V"}:                                                 inputStreamReset,
		{"java/io/InputStream", "markSupported", "()Z"}:                                         inputStreamMarkSupported,
		{"java/io/InputStream", "available", "()I"}:                                             inputStreamAvailable,
		{"java/io/InputStream", "close", "()V"}:                                                 inputStreamClose,
		{"java/io/ByteArrayInputStream", "<init>", "([B)V"}:                                     byteArrayInputStreamInit,
		{"java/io/ByteArrayOutputStream", "<init>", "()V"}:                                      byteArrayOutputStreamInit,
		{"java/io/ByteArrayOutputStream", "<init>", "(I)V"}:                                     byteArrayOutputStreamInitCapacity,
		{"java/io/ByteArrayOutputStream", "write", "(I)V"}:                                      byteArrayOutputStreamWriteOne,
		{"java/io/ByteArrayOutputStream", "write", "([BII)V"}:                                   byteArrayOutputStreamWriteRange,
		{"java/io/ByteArrayOutputStream", "toByteArray", "()[B"}:                                byteArrayOutputStreamToByteArray,
		{"java/io/ByteArrayOutputStream", "close", "()V"}:                                       byteArrayOutputStreamClose,
		{"java/io/OutputStream", "write", "([B)V"}:                                              outputStreamWriteArray,
		{"java/io/DataOutputStream", "<init>", "(Ljava/io/OutputStream;)V"}:                     dataOutputStreamInit,
		{"java/io/DataOutputStream", "writeByte", "(I)V"}:                                       dataOutputStreamWriteByte,
		{"java/io/DataOutputStream", "writeShort", "(I)V"}:                                      dataOutputStreamWriteShort,
		{"java/io/DataOutputStream", "writeBoolean", "(Z)V"}:                                    dataOutputStreamWriteBoolean,
		{"java/io/DataOutputStream", "writeInt", "(I)V"}:                                        dataOutputStreamWriteInt,
		{"java/io/DataOutputStream", "close", "()V"}:                                            dataOutputStreamClose,
		{"java/io/DataInputStream", "<init>", "(Ljava/io/InputStream;)V"}:                       dataInputStreamInit,
		{"java/io/DataInputStream", "read", "()I"}:                                              dataInputStreamReadOne,
		{"java/io/DataInputStream", "read", "([B)I"}:                                            dataInputStreamReadArray,
		{"java/io/DataInputStream", "read", "([BII)I"}:                                          dataInputStreamReadRange,
		{"java/io/DataInputStream", "available", "()I"}:                                         dataInputStreamAvailable,
		{"java/io/DataInputStream", "mark", "(I)V"}:                                             dataInputStreamMark,
		{"java/io/DataInputStream", "reset", "()V"}:                                             dataInputStreamReset,
		{"java/io/DataInputStream", "markSupported", "()Z"}:                                     dataInputStreamMarkSupported,
		{"java/io/DataInputStream", "close", "()V"}:                                             dataInputStreamClose,
		{"java/io/DataInputStream", "readUTF", "()Ljava/lang/String;"}:                          dataInputStreamReadUTF,
		{"java/io/DataInputStream", "readByte", "()B"}:                                          dataInputStreamReadByte,
		{"java/io/DataInputStream", "readShort", "()S"}:                                         dataInputStreamReadShort,
		{"java/io/DataInputStream", "readInt", "()I"}:                                           dataInputStreamReadInt,
		{"java/io/DataInputStream", "readUnsignedShort", "()I"}:                                 dataInputStreamReadUnsignedShort,
		{"java/io/DataInputStream", "readBoolean", "()Z"}:                                       dataInputStreamReadBoolean,
		{"java/io/DataInputStream", "readFully", "([B)V"}:                                       dataInputStreamReadFully,
		{"java/io/DataInputStream", "skipBytes", "(I)I"}:                                        dataInputStreamSkipBytes,
	}
	for key, method := range registrations {
		if err := registry.Register(key, method); err != nil {
			return err
		}
	}
	return nil
}

func inputStreamMarkSupported(_ context.Context, _ *Machine, _ Reference, _ []Value) (NativeResult, error) {
	return NativeResult{Value: IntValue(1), HasValue: true}, nil
}

func inputStreamMark(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	return NativeResult{}, machine.Heap.MarkInputStream(receiver)
}

func inputStreamReset(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	return NativeResult{}, machine.Heap.ResetInputStream(receiver)
}

func inputStreamAvailable(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	available, err := machine.Heap.AvailableInputStream(receiver)
	return NativeResult{Value: IntValue(available), HasValue: true}, err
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
		// Class.getResourceAsStream("/") names the class-path root rather than
		// a file. A JAR cannot expose that directory as an InputStream, so the
		// Java API result is null just like any other non-file resource.
		if resourceName == "" {
			return NativeResult{Value: ReferenceValue(0), HasValue: true}, nil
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
	if cleaned == "." && resourceName == "" {
		return "", nil
	}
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

func byteArrayOutputStreamInit(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	return NativeResult{}, machine.Heap.InitializeByteOutput(receiver, 32)
}

func byteArrayOutputStreamInitCapacity(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	capacity, _ := arguments[0].Int32()
	return NativeResult{}, machine.Heap.InitializeByteOutput(receiver, capacity)
}

func byteArrayOutputStreamWriteOne(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	value, _ := arguments[0].Int32()
	return NativeResult{}, machine.Heap.WriteByteOutput(receiver, []byte{byte(value)})
}

func byteArrayOutputStreamWriteRange(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	array, _ := arguments[0].Reference()
	offset, _ := arguments[1].Int32()
	length, _ := arguments[2].Int32()
	contents, err := machine.Heap.ByteArray(array)
	if err != nil {
		return NativeResult{}, err
	}
	if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(len(contents)) {
		return NativeResult{}, &JavaException{ClassName: "java/lang/IndexOutOfBoundsException", Message: "invalid output byte range"}
	}
	return NativeResult{}, machine.Heap.WriteByteOutput(receiver, contents[offset:offset+length])
}

func byteArrayOutputStreamToByteArray(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	contents, err := machine.Heap.ByteOutput(receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{Value: ReferenceValue(machine.Heap.AllocateByteArray(contents)), HasValue: true}, nil
}

func byteArrayOutputStreamClose(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
	return NativeResult{}, nil
}

func outputStreamWriteArray(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	array, _ := arguments[0].Reference()
	if array == 0 {
		return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "output bytes are null"}
	}
	contents, err := machine.Heap.ByteArray(array)
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{}, machine.Heap.WriteByteOutput(receiver, contents)
}

var dataOutputStreamOutputKey = FieldKey{Owner: "java/io/DataOutputStream", Name: "out", Descriptor: "Ljava/io/OutputStream;"}

func dataOutputStreamInit(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	output, err := arguments[0].Reference()
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{}, machine.Heap.PutField(receiver, dataOutputStreamOutputKey, ReferenceValue(output))
}

func dataOutputStreamOutput(machine *Machine, receiver Reference) (Reference, error) {
	value, found, err := machine.Heap.GetField(receiver, dataOutputStreamOutputKey)
	if err != nil || !found {
		return 0, fmt.Errorf("DataOutputStream %d is not initialized", receiver)
	}
	return value.Reference()
}

func dataOutputStreamWriteByte(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	output, err := dataOutputStreamOutput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	value, _ := arguments[0].Int32()
	return NativeResult{}, machine.Heap.WriteByteOutput(output, []byte{byte(value)})
}

func dataOutputStreamWriteShort(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	output, err := dataOutputStreamOutput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	value, _ := arguments[0].Int32()
	return NativeResult{}, machine.Heap.WriteByteOutput(output, []byte{byte(value >> 8), byte(value)})
}

func dataOutputStreamWriteBoolean(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	value := int32(0)
	if arguments[0].raw != 0 {
		value = 1
	}
	return dataOutputStreamWriteByte(ctx, machine, receiver, []Value{IntValue(value)})
}

func dataOutputStreamWriteInt(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	output, err := dataOutputStreamOutput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	value, _ := arguments[0].Int32()
	return NativeResult{}, machine.Heap.WriteByteOutput(output, []byte{byte(value >> 24), byte(value >> 16), byte(value >> 8), byte(value)})
}

func dataOutputStreamClose(context.Context, *Machine, Reference, []Value) (NativeResult, error) {
	return NativeResult{}, nil
}

var dataInputStreamInputKey = FieldKey{Owner: "java/io/DataInputStream", Name: "in", Descriptor: "Ljava/io/InputStream;"}

func dataInputStreamInit(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := arguments[0].Reference()
	if err != nil {
		return NativeResult{}, err
	}
	if input == 0 {
		return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "DataInputStream input is null"}
	}
	return NativeResult{}, machine.Heap.PutField(receiver, dataInputStreamInputKey, ReferenceValue(input))
}

func dataInputStreamInput(machine *Machine, receiver Reference) (Reference, error) {
	value, found, err := machine.Heap.GetField(receiver, dataInputStreamInputKey)
	if err != nil {
		return 0, err
	}
	if !found {
		return 0, fmt.Errorf("DataInputStream %d is not initialized", receiver)
	}
	return value.Reference()
}

func dataInputStreamReadOne(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamReadOne(ctx, machine, input, arguments)
}

func dataInputStreamReadArray(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamReadArray(ctx, machine, input, arguments)
}

func dataInputStreamReadRange(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamReadRange(ctx, machine, input, arguments)
}

func dataInputStreamAvailable(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamAvailable(ctx, machine, input, arguments)
}

func dataInputStreamMark(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamMark(ctx, machine, input, arguments)
}

func dataInputStreamReset(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamReset(ctx, machine, input, arguments)
}

func dataInputStreamMarkSupported(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	if _, err := dataInputStreamInput(machine, receiver); err != nil {
		return NativeResult{}, err
	}
	return inputStreamMarkSupported(ctx, machine, receiver, arguments)
}

func dataInputStreamClose(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	return inputStreamClose(ctx, machine, input, arguments)
}

func dataInputStreamReadUTF(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	header, err := readInputStreamFully(machine, input, 2)
	if err != nil {
		return NativeResult{}, err
	}
	length := int(header[0])<<8 | int(header[1])
	encoded, err := readInputStreamFully(machine, input, length)
	if err != nil {
		return NativeResult{}, err
	}
	decoded, err := decodeModifiedUTF8(encoded)
	if err != nil {
		return NativeResult{}, &JavaException{ClassName: "java/io/UTFDataFormatException", Message: err.Error()}
	}
	return NativeResult{Value: ReferenceValue(machine.Heap.AllocateString(decoded)), HasValue: true}, nil
}

func dataInputStreamReadBoolean(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := readInputStreamFully(machine, input, 1)
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{Value: IntValue(boolInt(contents[0] != 0)), HasValue: true}, nil
}

func dataInputStreamReadFully(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	destination, _ := arguments[0].Reference()
	if destination == 0 {
		return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "destination is null"}
	}
	length, err := machine.Heap.ArrayLength(destination)
	if err != nil {
		return NativeResult{}, err
	}
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := readInputStreamFully(machine, input, int(length))
	if err != nil {
		return NativeResult{}, err
	}
	for index, value := range contents {
		if err := machine.Heap.ArrayStore(destination, int32(index), IntValue(int32(int8(value)))); err != nil {
			return NativeResult{}, err
		}
	}
	return NativeResult{}, nil
}

func dataInputStreamReadUnsignedShort(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := readInputStreamFully(machine, input, 2)
	if err != nil {
		return NativeResult{}, err
	}
	value := int32(contents[0])<<8 | int32(contents[1])
	return NativeResult{Value: IntValue(value), HasValue: true}, nil
}

func dataInputStreamReadByte(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := readInputStreamFully(machine, input, 1)
	if err != nil {
		return NativeResult{}, err
	}
	return NativeResult{Value: IntValue(int32(int8(contents[0]))), HasValue: true}, nil
}

func dataInputStreamReadShort(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := readInputStreamFully(machine, input, 2)
	if err != nil {
		return NativeResult{}, err
	}
	value := int16(uint16(contents[0])<<8 | uint16(contents[1]))
	return NativeResult{Value: IntValue(int32(value)), HasValue: true}, nil
}

func dataInputStreamReadInt(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	contents, err := readInputStreamFully(machine, input, 4)
	if err != nil {
		return NativeResult{}, err
	}
	value := int32(uint32(contents[0])<<24 | uint32(contents[1])<<16 | uint32(contents[2])<<8 | uint32(contents[3]))
	return NativeResult{Value: IntValue(value), HasValue: true}, nil
}

func dataInputStreamSkipBytes(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
	input, err := dataInputStreamInput(machine, receiver)
	if err != nil {
		return NativeResult{}, err
	}
	amount, _ := arguments[0].Int32()
	if amount <= 0 {
		return NativeResult{Value: IntValue(0), HasValue: true}, nil
	}
	skipped, err := machine.Heap.SkipInputStream(input, int64(amount))
	return NativeResult{Value: IntValue(int32(skipped)), HasValue: err == nil}, err
}

func readInputStreamFully(machine *Machine, input Reference, length int) ([]byte, error) {
	buffer := make([]byte, length)
	offset := 0
	for offset < length {
		count, eof, err := machine.Heap.ReadInputStream(input, buffer[offset:])
		if err != nil {
			return nil, err
		}
		if eof || count == 0 {
			return nil, &JavaException{ClassName: "java/io/EOFException", Message: "unexpected end of input"}
		}
		offset += count
	}
	return buffer, nil
}

// decodeModifiedUTF8 implements the encoding used by DataInput.readUTF. Java
// encodes UTF-16 code units independently, including surrogate pairs.
func decodeModifiedUTF8(encoded []byte) (string, error) {
	units := make([]uint16, 0, len(encoded))
	for index := 0; index < len(encoded); {
		first := encoded[index]
		switch {
		case first&0x80 == 0:
			if first == 0 {
				return "", fmt.Errorf("zero byte in modified UTF-8")
			}
			units = append(units, uint16(first))
			index++
		case first&0xe0 == 0xc0:
			if index+1 >= len(encoded) || encoded[index+1]&0xc0 != 0x80 {
				return "", fmt.Errorf("malformed two-byte character at %d", index)
			}
			units = append(units, uint16(first&0x1f)<<6|uint16(encoded[index+1]&0x3f))
			index += 2
		case first&0xf0 == 0xe0:
			if index+2 >= len(encoded) || encoded[index+1]&0xc0 != 0x80 || encoded[index+2]&0xc0 != 0x80 {
				return "", fmt.Errorf("malformed three-byte character at %d", index)
			}
			units = append(units, uint16(first&0x0f)<<12|uint16(encoded[index+1]&0x3f)<<6|uint16(encoded[index+2]&0x3f))
			index += 3
		default:
			return "", fmt.Errorf("invalid modified UTF-8 byte at %d", index)
		}
	}
	return string(utf16.Decode(units)), nil
}

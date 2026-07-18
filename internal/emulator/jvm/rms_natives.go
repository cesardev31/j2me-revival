package jvm

import (
	"context"
	"errors"
	"fmt"

	"github.com/j2me-revival/j2me-revival/internal/storage/rms"
)

// RegisterRMSNatives exposes the MIDP RecordStore subset through an isolated
// suite-scoped service.
func RegisterRMSNatives(registry *NativeRegistry, service *rms.Service) error {
	if registry == nil || service == nil {
		return fmt.Errorf("native registry and RMS service are required")
	}
	nameField := FieldKey{Owner: "javax/microedition/rms/RecordStore", Name: "name", Descriptor: "Ljava/lang/String;"}
	closedField := FieldKey{Owner: "javax/microedition/rms/RecordStore", Name: "closed", Descriptor: "Z"}
	storeName := func(machine *Machine, receiver Reference) (string, error) {
		closed, found, err := machine.Heap.GetField(receiver, closedField)
		if err != nil {
			return "", err
		}
		if found && closed.raw != 0 {
			return "", &JavaException{ClassName: "javax/microedition/rms/RecordStoreNotOpenException", Message: "record store is closed"}
		}
		nameValue, found, err := machine.Heap.GetField(receiver, nameField)
		if err != nil || !found {
			return "", fmt.Errorf("RecordStore has no name")
		}
		nameReference, err := nameValue.Reference()
		if err != nil {
			return "", err
		}
		return machine.Heap.String(nameReference)
	}
	registrations := map[MethodKey]NativeMethod{
		{"javax/microedition/rms/RecordStore", "openRecordStore", "(Ljava/lang/String;Z)Ljavax/microedition/rms/RecordStore;"}: func(ctx context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
			nameReference, err := arguments[0].Reference()
			if err != nil {
				return NativeResult{}, err
			}
			name, err := machine.Heap.String(nameReference)
			if err != nil {
				return NativeResult{}, err
			}
			create := arguments[1].raw != 0
			if err := service.Open(ctx, name, create); err != nil {
				return NativeResult{}, rmsJavaError(err)
			}
			recordStore, err := machine.Heap.AllocateObject("javax/microedition/rms/RecordStore")
			if err != nil {
				return NativeResult{}, err
			}
			if err := machine.Heap.PutField(recordStore, nameField, ReferenceValue(nameReference)); err != nil {
				return NativeResult{}, err
			}
			return NativeResult{Value: ReferenceValue(recordStore), HasValue: true}, nil
		},
		{"javax/microedition/rms/RecordStore", "addRecord", "([BII)I"}: func(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
			name, err := storeName(machine, receiver)
			if err != nil {
				return NativeResult{}, err
			}
			data, err := recordSlice(machine, arguments)
			if err != nil {
				return NativeResult{}, err
			}
			id, err := service.Add(ctx, name, data)
			if err != nil {
				return NativeResult{}, rmsJavaError(err)
			}
			return NativeResult{Value: IntValue(id), HasValue: true}, nil
		},
		{"javax/microedition/rms/RecordStore", "setRecord", "(I[BII)V"}: func(ctx context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
			name, err := storeName(machine, receiver)
			if err != nil {
				return NativeResult{}, err
			}
			data, err := recordSlice(machine, arguments[1:])
			if err != nil {
				return NativeResult{}, err
			}
			id, _ := arguments[0].Int32()
			return NativeResult{}, rmsJavaError(service.Set(ctx, name, id, data))
		},
		{"javax/microedition/rms/RecordStore", "getRecord", "(I)[B"}: func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
			name, err := storeName(machine, receiver)
			if err != nil {
				return NativeResult{}, err
			}
			id, _ := arguments[0].Int32()
			data, err := service.Get(name, id)
			if err != nil {
				return NativeResult{}, rmsJavaError(err)
			}
			return NativeResult{Value: ReferenceValue(machine.Heap.AllocateByteArray(data)), HasValue: true}, nil
		},
		{"javax/microedition/rms/RecordStore", "getNumRecords", "()I"}: func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			name, err := storeName(machine, receiver)
			if err != nil {
				return NativeResult{}, err
			}
			count, err := service.Count(name)
			if err != nil {
				return NativeResult{}, rmsJavaError(err)
			}
			return NativeResult{Value: IntValue(count), HasValue: true}, nil
		},
		{"javax/microedition/rms/RecordStore", "closeRecordStore", "()V"}: func(_ context.Context, machine *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			name, err := storeName(machine, receiver)
			if err != nil {
				return NativeResult{}, err
			}
			if err := service.Close(name); err != nil {
				return NativeResult{}, rmsJavaError(err)
			}
			return NativeResult{}, machine.Heap.PutField(receiver, closedField, IntValue(1))
		},
	}
	for key, method := range registrations {
		if err := registry.Register(key, method); err != nil {
			return err
		}
	}
	return nil
}

func recordSlice(machine *Machine, arguments []Value) ([]byte, error) {
	reference, err := arguments[0].Reference()
	if err != nil {
		return nil, err
	}
	offset, err := arguments[1].Int32()
	if err != nil {
		return nil, err
	}
	length, err := arguments[2].Int32()
	if err != nil {
		return nil, err
	}
	// MIDP RMS permits a null data array when numBytes is zero. Games use
	// this to create an empty first record before replacing its contents.
	if reference == 0 {
		if offset == 0 && length == 0 {
			return []byte{}, nil
		}
		return nil, &JavaException{ClassName: "java/lang/NullPointerException", Message: "record data is null"}
	}
	contents, err := machine.Heap.ByteArray(reference)
	if err != nil {
		return nil, err
	}
	if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(len(contents)) {
		return nil, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "invalid record slice"}
	}
	return append([]byte(nil), contents[offset:offset+length]...), nil
}

func rmsJavaError(err error) error {
	if err == nil {
		return nil
	}
	var missingStore *rms.StoreNotFoundError
	if errors.As(err, &missingStore) {
		return &JavaException{ClassName: "javax/microedition/rms/RecordStoreNotFoundException", Message: err.Error()}
	}
	var missingRecord *rms.RecordNotFoundError
	if errors.As(err, &missingRecord) {
		return &JavaException{ClassName: "javax/microedition/rms/InvalidRecordIDException", Message: err.Error()}
	}
	var notOpen *rms.NotOpenError
	if errors.As(err, &notOpen) {
		return &JavaException{ClassName: "javax/microedition/rms/RecordStoreNotOpenException", Message: err.Error()}
	}
	return &JavaException{ClassName: "javax/microedition/rms/RecordStoreException", Message: err.Error()}
}

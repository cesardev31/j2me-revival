package jvm

import (
	"context"
	"fmt"
	"sync"

	"github.com/j2me-revival/j2me-revival/internal/graphics/bitmap"
)

// ImageStore binds Java Image references to UI-independent RGBA bitmaps.
type ImageStore struct {
	mu     sync.RWMutex
	images map[Reference]bitmap.Image
}

func NewImageStore() *ImageStore {
	return &ImageStore{images: make(map[Reference]bitmap.Image)}
}

func (s *ImageStore) bind(reference Reference, image bitmap.Image) {
	s.mu.Lock()
	s.images[reference] = image
	s.mu.Unlock()
}

// Get returns the immutable bitmap associated with a Java Image.
func (s *ImageStore) Get(reference Reference) (bitmap.Image, error) {
	s.mu.RLock()
	image, found := s.images[reference]
	s.mu.RUnlock()
	if !found {
		return bitmap.Image{}, fmt.Errorf("unknown LCDUI Image reference %d", reference)
	}
	return image, nil
}

// RegisterLCDUIImageNatives installs the image creation subset independently
// from the JVM core so future graphics backends can replace it.
func RegisterLCDUIImageNatives(registry *NativeRegistry, images *ImageStore) error {
	if registry == nil || images == nil {
		return fmt.Errorf("native registry and image store are required")
	}
	createRGBImage := MethodKey{"javax/microedition/lcdui/Image", "createRGBImage", "([IIIZ)Ljavax/microedition/lcdui/Image;"}
	if err := registry.Register(createRGBImage, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		sourceReference, err := arguments[0].Reference()
		if err != nil {
			return NativeResult{}, err
		}
		if sourceReference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "RGB data is null"}
		}
		width, _ := arguments[1].Int32()
		height, _ := arguments[2].Int32()
		packed, err := intArray(machine.Heap, sourceReference)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: err.Error()}
		}
		image, err := bitmap.FromARGB(packed, int(width), int(height), arguments[3].raw != 0)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: err.Error()}
		}
		reference, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Image")
		if err != nil {
			return NativeResult{}, err
		}
		images.bind(reference, image)
		return NativeResult{Value: ReferenceValue(reference), HasValue: true}, nil
	}); err != nil {
		return err
	}
	for _, registration := range []struct {
		key       MethodKey
		dimension func(bitmap.Image) int
	}{
		{MethodKey{"javax/microedition/lcdui/Image", "getWidth", "()I"}, bitmap.Image.Width},
		{MethodKey{"javax/microedition/lcdui/Image", "getHeight", "()I"}, bitmap.Image.Height},
	} {
		registration := registration
		if err := registry.Register(registration.key, func(_ context.Context, _ *Machine, receiver Reference, _ []Value) (NativeResult, error) {
			image, err := images.Get(receiver)
			if err != nil {
				return NativeResult{}, err
			}
			return NativeResult{Value: IntValue(int32(registration.dimension(image))), HasValue: true}, nil
		}); err != nil {
			return err
		}
	}
	return nil
}

func intArray(heap *Heap, reference Reference) ([]int32, error) {
	length, err := heap.ArrayLength(reference)
	if err != nil {
		return nil, err
	}
	values := make([]int32, length)
	for index := int32(0); index < length; index++ {
		value, component, err := heap.ArrayLoad(reference, index)
		if err != nil {
			return nil, err
		}
		if component != "I" {
			return nil, fmt.Errorf("reference %d is not int[]", reference)
		}
		values[index], err = value.Int32()
		if err != nil {
			return nil, err
		}
	}
	return values, nil
}

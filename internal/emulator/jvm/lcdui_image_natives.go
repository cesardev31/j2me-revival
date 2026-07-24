package jvm

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync"

	"github.com/j2me-revival/j2me-revival/internal/graphics/bitmap"
	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
	"github.com/j2me-revival/j2me-revival/internal/resources"
)

type storedImage struct {
	bitmap  bitmap.Image
	surface *framebuffer.Buffer
}

func RegisterLCDUIImageResourceNative(registry *NativeRegistry, images *ImageStore, provider resources.Provider) error {
	if registry == nil || images == nil || provider == nil {
		return fmt.Errorf("image resource dependencies are required")
	}
	return registry.Register(MethodKey{"javax/microedition/lcdui/Image", "createImage", "(Ljava/lang/String;)Ljavax/microedition/lcdui/Image;"}, func(ctx context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		pathReference, err := arguments[0].Reference()
		if err != nil || pathReference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "image path is null"}
		}
		resourcePath, err := machine.Heap.String(pathReference)
		if err != nil {
			return NativeResult{}, err
		}
		resourcePath = strings.TrimPrefix(resourcePath, "/")
		reader, err := provider.Open(ctx, resourcePath)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/io/IOException", Message: err.Error()}
		}
		defer reader.Close()
		contents, err := io.ReadAll(reader)
		if err != nil {
			return NativeResult{}, err
		}
		image, err := bitmap.Decode(contents)
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: err.Error()}
		}
		reference, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Image")
		if err != nil {
			return NativeResult{}, err
		}
		images.bind(reference, image)
		return NativeResult{Value: ReferenceValue(reference), HasValue: true}, nil
	})
}

// ImageStore binds Java Image references to UI-independent RGBA bitmaps.
type ImageStore struct {
	mu     sync.RWMutex
	images map[Reference]storedImage
}

func NewImageStore() *ImageStore {
	return &ImageStore{images: make(map[Reference]storedImage)}
}

func (s *ImageStore) Sweep(dead []Reference) {
	s.mu.Lock()
	for _, reference := range dead {
		delete(s.images, reference)
	}
	s.mu.Unlock()
}

func (s *ImageStore) bind(reference Reference, image bitmap.Image) {
	s.mu.Lock()
	s.images[reference] = storedImage{bitmap: image}
	s.mu.Unlock()
}

func (s *ImageStore) bindSurface(reference Reference, surface *framebuffer.Buffer) {
	s.mu.Lock()
	s.images[reference] = storedImage{surface: surface}
	s.mu.Unlock()
}

// Get returns the immutable bitmap associated with a Java Image.
func (s *ImageStore) Get(reference Reference) (bitmap.Image, error) {
	if reference == 0 {
		return bitmap.Image{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "image is null"}
	}
	s.mu.RLock()
	stored, found := s.images[reference]
	s.mu.RUnlock()
	if !found {
		return bitmap.Image{}, fmt.Errorf("unknown LCDUI Image reference %d", reference)
	}
	if stored.surface == nil {
		return stored.bitmap, nil
	}
	frame, err := stored.surface.Snapshot()
	if err != nil {
		return bitmap.Image{}, err
	}
	return bitmap.FromRGBA(frame.Pixels, frame.Width, frame.Height, frame.Stride)
}

func (s *ImageStore) surface(reference Reference) (*framebuffer.Buffer, bool) {
	s.mu.RLock()
	stored, found := s.images[reference]
	s.mu.RUnlock()
	return stored.surface, found && stored.surface != nil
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
	if err := registry.Register(MethodKey{"javax/microedition/lcdui/Image", "createImage", "([BII)Ljavax/microedition/lcdui/Image;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		reference, err := arguments[0].Reference()
		if err != nil || reference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "encoded image is null"}
		}
		contents, err := machine.Heap.ByteArray(reference)
		if err != nil {
			return NativeResult{}, err
		}
		offset, _ := arguments[1].Int32()
		length, _ := arguments[2].Int32()
		if offset < 0 || length < 0 || int64(offset)+int64(length) > int64(len(contents)) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "invalid encoded image range"}
		}
		image, err := bitmap.Decode(contents[offset : offset+length])
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: err.Error()}
		}
		imageReference, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Image")
		if err != nil {
			return NativeResult{}, err
		}
		images.bind(imageReference, image)
		return NativeResult{Value: ReferenceValue(imageReference), HasValue: true}, nil
	}); err != nil {
		return err
	}
	if err := registry.Register(MethodKey{"javax/microedition/lcdui/Image", "createImage", "(II)Ljavax/microedition/lcdui/Image;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		width, _ := arguments[0].Int32()
		height, _ := arguments[1].Int32()
		surface, err := framebuffer.New(int(width), int(height))
		if err != nil {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: err.Error()}
		}
		reference, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Image")
		if err != nil {
			return NativeResult{}, err
		}
		images.bindSurface(reference, surface)
		return NativeResult{Value: ReferenceValue(reference), HasValue: true}, nil
	}); err != nil {
		return err
	}
	if err := registry.Register(MethodKey{"javax/microedition/lcdui/Image", "createImage", "(Ljavax/microedition/lcdui/Image;)Ljavax/microedition/lcdui/Image;"}, func(_ context.Context, machine *Machine, _ Reference, arguments []Value) (NativeResult, error) {
		sourceReference, _ := arguments[0].Reference()
		if sourceReference == 0 {
			return NativeResult{}, &JavaException{ClassName: "java/lang/NullPointerException", Message: "source image is null"}
		}
		source, err := images.Get(sourceReference)
		if err != nil {
			return NativeResult{}, err
		}
		copyImage, err := bitmap.FromRGBA(source.Pixels(), source.Width(), source.Height(), source.Width()*4)
		if err != nil {
			return NativeResult{}, err
		}
		reference, err := machine.Heap.AllocateObject("javax/microedition/lcdui/Image")
		if err != nil {
			return NativeResult{}, err
		}
		images.bind(reference, copyImage)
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
	if err := registry.Register(MethodKey{"javax/microedition/lcdui/Image", "getRGB", "([IIIIIII)V"}, func(_ context.Context, machine *Machine, receiver Reference, arguments []Value) (NativeResult, error) {
		destination, _ := arguments[0].Reference()
		offset, _ := arguments[1].Int32()
		scanLength, _ := arguments[2].Int32()
		x, _ := arguments[3].Int32()
		y, _ := arguments[4].Int32()
		width, _ := arguments[5].Int32()
		height, _ := arguments[6].Int32()
		image, err := images.Get(receiver)
		if err != nil {
			return NativeResult{}, err
		}
		if x < 0 || y < 0 || width < 0 || height < 0 || int64(x)+int64(width) > int64(image.Width()) || int64(y)+int64(height) > int64(image.Height()) {
			return NativeResult{}, &JavaException{ClassName: "java/lang/IllegalArgumentException", Message: "getRGB region outside image"}
		}
		pixels := image.Pixels()
		for row := int32(0); row < height; row++ {
			for column := int32(0); column < width; column++ {
				destinationIndex := offset + row*scanLength + column
				if destinationIndex < 0 {
					return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "getRGB destination outside int[]"}
				}
				sourceOffset := ((int(y+row)*image.Width() + int(x+column)) * 4)
				packed := int32(uint32(pixels[sourceOffset+3])<<24 | uint32(pixels[sourceOffset])<<16 | uint32(pixels[sourceOffset+1])<<8 | uint32(pixels[sourceOffset+2]))
				if err := machine.Heap.ArrayStore(destination, destinationIndex, IntValue(packed)); err != nil {
					return NativeResult{}, &JavaException{ClassName: "java/lang/ArrayIndexOutOfBoundsException", Message: "getRGB destination outside int[]"}
				}
			}
		}
		return NativeResult{}, nil
	}); err != nil {
		return err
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

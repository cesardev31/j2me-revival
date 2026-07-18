// Package compatibility models device and game compatibility decisions.
package compatibility

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"sort"
	"strings"

	"github.com/j2me-revival/j2me-revival/api"
	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	engineaudio "github.com/j2me-revival/j2me-revival/internal/audio"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classloader"
	"github.com/j2me-revival/j2me-revival/internal/emulator/jvm"
	"github.com/j2me-revival/j2me-revival/internal/graphics/framebuffer"
	"github.com/j2me-revival/j2me-revival/internal/resources"
	memoryStore "github.com/j2me-revival/j2me-revival/internal/storage/memory"
	rmsStore "github.com/j2me-revival/j2me-revival/internal/storage/rms"
)

// Report contains compatibility findings without prescribing UI presentation.
type Report struct{ Issues []string }

// MethodRequirement is one distinct host API referenced by application
// bytecode, together with the classes that use it.
type MethodRequirement struct {
	ClassName  string
	Name       string
	Descriptor string
	UsedBy     []string
}

func (m MethodRequirement) String() string {
	return m.ClassName + "." + m.Name + m.Descriptor
}

// LinkageReport describes static host-method coverage without executing the
// MIDlet. It catches missing CLDC/MIDP/vendor APIs across every class in a JAR.
type LinkageReport struct {
	Game       string
	Classes    int
	Referenced int
	Supported  int
	Missing    []MethodRequirement
}

// Checker evaluates declared requirements against an emulated device profile.
type Checker interface {
	Check(api.GameMetadata) (Report, error)
}

// AuditJAR statically links all host method references in a JAR against the
// same native families used by a running session.
func AuditJAR(ctx context.Context, filename string) (LinkageReport, error) {
	file, err := os.Open(filename)
	if err != nil {
		return LinkageReport{}, fmt.Errorf("open JAR: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return LinkageReport{}, fmt.Errorf("stat JAR: %w", err)
	}
	inspector := jararchive.NewInspector()
	metadata, err := inspector.Inspect(ctx, file, info.Size())
	if err != nil {
		return LinkageReport{}, err
	}
	names, err := inspector.ClassNames(ctx, file, info.Size())
	if err != nil {
		return LinkageReport{}, err
	}
	loader := classloader.NewArchiveLoader(inspector, file, info.Size())
	uses := make(map[jvm.MethodKey]map[string]struct{})
	for _, name := range names {
		class, err := loader.Load(ctx, name)
		if err != nil {
			return LinkageReport{}, err
		}
		collectHostMethods(class, uses)
	}
	registry, err := compatibilityRegistry()
	if err != nil {
		return LinkageReport{}, err
	}
	report := LinkageReport{Game: metadata.Name, Classes: len(names), Referenced: len(uses)}
	for key, callers := range uses {
		if registry.Supports(key) {
			report.Supported++
			continue
		}
		usedBy := make([]string, 0, len(callers))
		for caller := range callers {
			usedBy = append(usedBy, caller)
		}
		sort.Strings(usedBy)
		report.Missing = append(report.Missing, MethodRequirement{
			ClassName: key.ClassName, Name: key.Name,
			Descriptor: key.Descriptor, UsedBy: usedBy,
		})
	}
	sort.Slice(report.Missing, func(i, k int) bool {
		return report.Missing[i].String() < report.Missing[k].String()
	})
	return report, nil
}

func collectHostMethods(class *classfile.Class, uses map[jvm.MethodKey]map[string]struct{}) {
	for index := 1; index < len(class.Pool); index++ {
		entry := class.Pool[index]
		if entry.Tag != classfile.ConstantMethodRef && entry.Tag != classfile.ConstantInterfaceMethodRef {
			continue
		}
		reference, err := class.Pool.MemberReference(uint16(index))
		if err != nil || !isHostClass(reference.ClassName) {
			continue
		}
		if reference.Name != "<init>" {
			if _, implementedByApplication := class.FindMethod(reference.Name, reference.Descriptor); implementedByApplication {
				continue
			}
		}
		key := jvm.MethodKey{ClassName: reference.ClassName, Name: reference.Name, Descriptor: reference.Descriptor}
		if uses[key] == nil {
			uses[key] = make(map[string]struct{})
		}
		uses[key][class.Name] = struct{}{}
	}
}

func isHostClass(name string) bool {
	return strings.HasPrefix(name, "java/") || strings.HasPrefix(name, "javax/") || strings.HasPrefix(name, "com/nokia/mid/ui/")
}

type emptyResources struct{}

func (emptyResources) Open(context.Context, string) (io.ReadCloser, error) {
	return nil, fs.ErrNotExist
}

var _ resources.Provider = emptyResources{}

func compatibilityRegistry() (*jvm.NativeRegistry, error) {
	registry := jvm.NewCLDCNatives(nil)
	provider := emptyResources{}
	if err := jvm.RegisterResourceNatives(registry, provider); err != nil {
		return nil, err
	}
	images := jvm.NewImageStore()
	if err := jvm.RegisterLCDUIImageNatives(registry, images); err != nil {
		return nil, err
	}
	if err := jvm.RegisterLCDUIImageResourceNative(registry, images, provider); err != nil {
		return nil, err
	}
	screen, err := framebuffer.New(240, 320)
	if err != nil {
		return nil, err
	}
	if err := jvm.RegisterLCDUIGraphicsNatives(registry, images, jvm.NewGraphicsStore(), screen); err != nil {
		return nil, err
	}
	audio, err := engineaudio.NewService(engineaudio.DiscardSink{})
	if err != nil {
		return nil, err
	}
	media, err := jvm.NewMediaStore(audio)
	if err != nil {
		return nil, err
	}
	if err := jvm.RegisterMediaNatives(registry, media); err != nil {
		return nil, err
	}
	rms, err := rmsStore.New(memoryStore.New(), "compatibility-audit")
	if err != nil {
		return nil, err
	}
	if err := jvm.RegisterRMSNatives(registry, rms); err != nil {
		return nil, err
	}
	return registry, nil
}

// Command j2me-revival is the future desktop engine host.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/j2me-revival/j2me-revival/api"
	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	"github.com/j2me-revival/j2me-revival/internal/config"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bytecode"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classloader"
	"github.com/j2me-revival/j2me-revival/internal/emulator/jvm"
	"github.com/j2me-revival/j2me-revival/internal/logger"
	memorystore "github.com/j2me-revival/j2me-revival/internal/storage/memory"
	rmsstore "github.com/j2me-revival/j2me-revival/internal/storage/rms"
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(arguments []string, stdout, stderr io.Writer) int {
	cfg, err := config.FromEnvironment()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}

	if len(arguments) == 0 {
		log := logger.New(stderr, cfg.LogLevel)
		log.Info("j2me-revival engine", "status", "architecture phase")
		printUsage(stderr)
		return 0
	}

	switch arguments[0] {
	case "inspect":
		if len(arguments) != 2 {
			fmt.Fprintln(stderr, "inspect requires exactly one JAR path")
			printUsage(stderr)
			return 2
		}
		if err := inspectJAR(context.Background(), arguments[1], stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "disasm":
		if len(arguments) != 3 {
			fmt.Fprintln(stderr, "disasm requires a JAR path and method name")
			printUsage(stderr)
			return 2
		}
		if err := disassembleJAR(context.Background(), arguments[1], arguments[2], stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "verify":
		if len(arguments) != 2 {
			fmt.Fprintln(stderr, "verify requires exactly one JAR path")
			printUsage(stderr)
			return 2
		}
		if err := verifyJAR(context.Background(), arguments[1], stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "probe":
		if len(arguments) != 2 {
			fmt.Fprintln(stderr, "probe requires exactly one JAR path")
			printUsage(stderr)
			return 2
		}
		if err := probeJAR(context.Background(), arguments[1], stdout); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		return 0
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", arguments[0])
		printUsage(stderr)
		return 2
	}
}

func inspectJAR(ctx context.Context, filename string, output io.Writer) error {
	loaded, err := loadMIDlet(ctx, filename)
	if err != nil {
		return err
	}
	metadata := loaded.metadata
	mainClass := loaded.class

	fmt.Fprintf(output, "Name: %s\n", metadata.Name)
	fmt.Fprintf(output, "Vendor: %s\n", metadata.Vendor)
	fmt.Fprintf(output, "Version: %s\n", metadata.Version)
	fmt.Fprintf(output, "Main MIDlet: %s\n", metadata.MIDletClass)
	fmt.Fprintf(output, "Icon: %s\n", metadata.IconPath)
	fmt.Fprintf(output, "Configuration: %s\n", metadata.RequiredCLDC)
	fmt.Fprintf(output, "Profile: %s\n", metadata.RequiredMIDP)
	fmt.Fprintf(output, "Class version: %d.%d\n", mainClass.MajorVersion, mainClass.MinorVersion)
	fmt.Fprintf(output, "Superclass: %s\n", mainClass.SuperName)
	fmt.Fprintf(output, "Methods: %d\n", len(mainClass.Methods))
	if _, found := mainClass.FindMethod("startApp", "()V"); found {
		fmt.Fprintln(output, "Lifecycle entrypoint: startApp()V")
	}
	return nil
}

type loadedMIDlet struct {
	metadata api.GameMetadata
	class    *classfile.Class
}

func loadMIDlet(ctx context.Context, filename string) (loadedMIDlet, error) {
	file, err := os.Open(filename)
	if err != nil {
		return loadedMIDlet{}, fmt.Errorf("open JAR: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return loadedMIDlet{}, fmt.Errorf("stat JAR: %w", err)
	}
	inspector := jararchive.NewInspector()
	metadata, err := inspector.Inspect(ctx, file, info.Size())
	if err != nil {
		return loadedMIDlet{}, err
	}
	loader := classloader.NewArchiveLoader(inspector, file, info.Size())
	mainClass, err := loader.Load(ctx, metadata.MIDletClass)
	if err != nil {
		return loadedMIDlet{}, fmt.Errorf("load main class: %w", err)
	}
	return loadedMIDlet{metadata: metadata, class: mainClass}, nil
}

func disassembleJAR(ctx context.Context, filename, methodName string, output io.Writer) error {
	loaded, err := loadMIDlet(ctx, filename)
	if err != nil {
		return err
	}
	found := false
	for index := range loaded.class.Methods {
		method := &loaded.class.Methods[index]
		if method.Name != methodName {
			continue
		}
		found = true
		if method.Code == nil {
			fmt.Fprintf(output, "%s%s: no Code attribute\n", method.Name, method.Descriptor)
			continue
		}
		instructions, err := bytecode.DecodeAll(method.Code.Bytecode)
		if err != nil {
			return fmt.Errorf("decode %s%s: %w", method.Name, method.Descriptor, err)
		}
		fmt.Fprintf(output, "%s.%s%s stack=%d locals=%d\n", loaded.class.Name, method.Name, method.Descriptor, method.Code.MaxStack, method.Code.MaxLocals)
		for _, instruction := range instructions {
			fmt.Fprintf(output, "  %04d  %-18s %s\n", instruction.Offset, instruction.Mnemonic, describeOperands(instruction, loaded.class.Pool))
		}
	}
	if !found {
		return fmt.Errorf("method %q not found in %s", methodName, loaded.class.Name)
	}
	return nil
}

func describeOperands(instruction bytecode.Instruction, pool classfile.ConstantPool) string {
	if len(instruction.Operands) == 0 {
		return ""
	}
	raw := fmt.Sprintf("% x", instruction.Operands)
	var index uint16
	switch instruction.Opcode {
	case 0x12:
		index = uint16(instruction.Operands[0])
	case 0x13, 0x14, 0xb2, 0xb3, 0xb4, 0xb5, 0xb6, 0xb7, 0xb8, 0xbb, 0xbd, 0xc0, 0xc1:
		index = uint16(instruction.Operands[0])<<8 | uint16(instruction.Operands[1])
	default:
		return raw
	}
	if reference, err := pool.MemberReference(index); err == nil {
		return fmt.Sprintf("#%d %s.%s%s", index, reference.ClassName, reference.Name, reference.Descriptor)
	}
	entry, err := pool.Entry(index)
	if err != nil {
		return raw
	}
	if entry.Tag == classfile.ConstantClass {
		if name, ok := pool.ClassName(index); ok {
			return fmt.Sprintf("#%d %s", index, name)
		}
	}
	if entry.Tag == classfile.ConstantString {
		if value, ok := pool.UTF8(entry.First); ok {
			return fmt.Sprintf("#%d %q", index, value)
		}
	}
	return strings.TrimSpace(fmt.Sprintf("#%d %s", index, raw))
}

func verifyJAR(ctx context.Context, filename string, output io.Writer) error {
	file, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("open JAR: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat JAR: %w", err)
	}
	inspector := jararchive.NewInspector()
	metadata, err := inspector.Inspect(ctx, file, info.Size())
	if err != nil {
		return err
	}
	names, err := inspector.ClassNames(ctx, file, info.Size())
	if err != nil {
		return err
	}
	loader := classloader.NewArchiveLoader(inspector, file, info.Size())
	methodCount := 0
	instructionCount := 0
	for _, name := range names {
		class, err := loader.Load(ctx, name)
		if err != nil {
			return err
		}
		for index := range class.Methods {
			method := &class.Methods[index]
			methodCount++
			if method.Code == nil {
				continue
			}
			instructions, err := bytecode.DecodeAll(method.Code.Bytecode)
			if err != nil {
				return fmt.Errorf("decode %s.%s%s: %w", class.Name, method.Name, method.Descriptor, err)
			}
			instructionCount += len(instructions)
		}
	}
	fmt.Fprintf(output, "Verified: %s\n", metadata.Name)
	fmt.Fprintf(output, "Classes: %d\n", len(names))
	fmt.Fprintf(output, "Methods: %d\n", methodCount)
	fmt.Fprintf(output, "Instructions: %d\n", instructionCount)
	return nil
}

func probeJAR(ctx context.Context, filename string, output io.Writer) error {
	file, err := os.Open(filename)
	if err != nil {
		return fmt.Errorf("open JAR: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return fmt.Errorf("stat JAR: %w", err)
	}
	inspector := jararchive.NewInspector()
	metadata, err := inspector.Inspect(ctx, file, info.Size())
	if err != nil {
		return err
	}
	loader := classloader.NewArchiveLoader(inspector, file, info.Size())
	class, err := loader.Load(ctx, metadata.MIDletClass)
	if err != nil {
		return err
	}
	constructor, found := class.FindMethod("<init>", "()V")
	if !found {
		return fmt.Errorf("%s has no default constructor", class.Name)
	}
	heap := jvm.NewHeap()
	receiver, err := heap.AllocateObject(class.Name)
	if err != nil {
		return err
	}
	properties := map[string]string{
		"MIDlet-Name":    metadata.Name,
		"MIDlet-Vendor":  metadata.Vendor,
		"MIDlet-Version": metadata.Version,
	}
	natives := jvm.NewCLDCNatives(properties)
	resourceProvider := jararchive.NewResourceProvider(inspector, file, info.Size())
	if err := jvm.RegisterResourceNatives(natives, resourceProvider); err != nil {
		return err
	}
	rmsService, err := rmsstore.New(memorystore.New(), metadata.Vendor+":"+metadata.Name)
	if err != nil {
		return err
	}
	if err := jvm.RegisterRMSNatives(natives, rmsService); err != nil {
		return err
	}
	if err := jvm.RegisterLCDUIImageNatives(natives, jvm.NewImageStore()); err != nil {
		return err
	}
	machine := jvm.NewMachine(loader, heap, natives)
	result, err := machine.Execute(ctx, class, constructor, []jvm.Value{jvm.ReferenceValue(receiver)}, 100_000)
	if err != nil {
		var unsupported *jvm.UnsupportedOpcodeError
		var missingMethod *jvm.MissingMethodError
		if errors.As(err, &unsupported) || errors.As(err, &missingMethod) {
			fmt.Fprintf(output, "Constructor probe: %s\n", metadata.Name)
			fmt.Fprintf(output, "Executed instructions: %d\n", result.Instructions)
			fmt.Fprintf(output, "Call depth at boundary: %d\n", result.Depth)
			fmt.Fprintf(output, "Next runtime boundary: %v\n", err)
			return nil
		}
		return err
	}
	fmt.Fprintf(output, "Constructor completed: %s\n", metadata.Name)
	fmt.Fprintf(output, "Executed instructions: %d\n", result.Instructions)
	fmt.Fprintf(output, "Pending runnables: %d\n", machine.PendingRunnableCount())
	startApp, found := class.FindMethod("startApp", "()V")
	if !found {
		return fmt.Errorf("%s has no startApp()V", class.Name)
	}
	startResult, err := machine.Execute(ctx, class, startApp, []jvm.Value{jvm.ReferenceValue(receiver)}, 100_000)
	if err != nil {
		var unsupported *jvm.UnsupportedOpcodeError
		var missingMethod *jvm.MissingMethodError
		if errors.As(err, &unsupported) || errors.As(err, &missingMethod) {
			fmt.Fprintf(output, "startApp instructions: %d\n", startResult.Instructions)
			fmt.Fprintf(output, "startApp boundary: %v\n", err)
			return nil
		}
		return err
	}
	fmt.Fprintf(output, "startApp completed: %d instructions\n", startResult.Instructions)
	if runnable, ok := machine.DequeueRunnable(); ok {
		className, err := heap.ClassName(runnable)
		if err != nil {
			return err
		}
		runnableClass, err := loader.Load(ctx, className)
		if err != nil {
			return err
		}
		runMethod, found := runnableClass.FindMethod("run", "()V")
		if !found {
			return fmt.Errorf("scheduled %s has no run()V", className)
		}
		runResult, runErr := machine.Execute(ctx, runnableClass, runMethod, []jvm.Value{jvm.ReferenceValue(runnable)}, 100_000)
		if runErr != nil {
			fmt.Fprintf(output, "Game loop instructions: %d\n", runResult.Instructions)
			fmt.Fprintf(output, "Game loop boundary: %v\n", runErr)
			return nil
		}
		fmt.Fprintf(output, "Game loop yielded: %d instructions\n", runResult.Instructions)
	}
	return nil
}

func printUsage(output io.Writer) {
	fmt.Fprintln(output, "usage:")
	fmt.Fprintln(output, "  j2me-revival inspect <game.jar>")
	fmt.Fprintln(output, "  j2me-revival disasm <game.jar> <method>")
	fmt.Fprintln(output, "  j2me-revival verify <game.jar>")
	fmt.Fprintln(output, "  j2me-revival probe <game.jar>")
}

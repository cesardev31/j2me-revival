// Command j2me-revival is the future desktop engine host.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/j2me-revival/j2me-revival/api"
	jararchive "github.com/j2me-revival/j2me-revival/internal/archive/jar"
	"github.com/j2me-revival/j2me-revival/internal/compatibility"
	"github.com/j2me-revival/j2me-revival/internal/config"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bootstrap"
	"github.com/j2me-revival/j2me-revival/internal/emulator/bytecode"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classfile"
	"github.com/j2me-revival/j2me-revival/internal/emulator/classloader"
	"github.com/j2me-revival/j2me-revival/internal/logger"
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
	case "compat":
		if len(arguments) != 2 {
			fmt.Fprintln(stderr, "compat requires one JAR or directory path")
			printUsage(stderr)
			return 2
		}
		missing, err := auditCompatibility(context.Background(), arguments[1], stdout)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
		if missing > 0 {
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

func auditCompatibility(ctx context.Context, path string, output io.Writer) (int, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	paths := []string{path}
	if info.IsDir() {
		paths = nil
		err = filepath.WalkDir(path, func(candidate string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if !entry.IsDir() && strings.EqualFold(filepath.Ext(candidate), ".jar") {
				paths = append(paths, candidate)
			}
			return nil
		})
		if err != nil {
			return 0, err
		}
		sort.Strings(paths)
	}
	if len(paths) == 0 {
		return 0, fmt.Errorf("no JAR files found in %s", path)
	}
	missingTotal := 0
	for _, filename := range paths {
		report, err := compatibility.AuditJAR(ctx, filename)
		if err != nil {
			return missingTotal, fmt.Errorf("audit %s: %w", filename, err)
		}
		fmt.Fprintf(output, "%s: %d/%d host methods supported (%d classes)\n", report.Game, report.Supported, report.Referenced, report.Classes)
		for _, missing := range report.Missing {
			fmt.Fprintf(output, "  MISSING %s  used by %s\n", missing.String(), strings.Join(missing.UsedBy, ", "))
		}
		missingTotal += len(report.Missing)
	}
	fmt.Fprintf(output, "Compatibility audit: %d JAR(s), %d missing host method(s)\n", len(paths), missingTotal)
	return missingTotal, nil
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
	result, err := bootstrap.Probe(ctx, filename, 100_000)
	if err != nil {
		return err
	}
	if result.ConstructorCompleted {
		fmt.Fprintf(output, "Constructor completed: %s\n", result.Name)
	} else {
		fmt.Fprintf(output, "Constructor boundary: %s\n", result.Name)
	}
	fmt.Fprintf(output, "Executed instructions: %d\n", result.ConstructorInstructions)
	fmt.Fprintf(output, "Pending runnables: %d\n", result.PendingRunnables)
	if !result.ConstructorCompleted {
		fmt.Fprintf(output, "Next runtime boundary: %v\n", result.Boundary)
		fmt.Fprintf(output, "Framebuffer: %dx%d sequence=%d\n", result.Frame.Width, result.Frame.Height, result.Frame.Sequence)
		return nil
	}
	if result.StartCompleted {
		fmt.Fprintf(output, "startApp completed: %d instructions\n", result.StartInstructions)
	} else {
		fmt.Fprintf(output, "startApp boundary: %d instructions\n", result.StartInstructions)
		fmt.Fprintf(output, "Next runtime boundary: %v\n", result.Boundary)
		fmt.Fprintf(output, "Framebuffer: %dx%d sequence=%d\n", result.Frame.Width, result.Frame.Height, result.Frame.Sequence)
		return nil
	}
	if result.Boundary != nil {
		fmt.Fprintf(output, "Game loop instructions: %d\n", result.RunInstructions)
		fmt.Fprintf(output, "Game loop boundary: %v\n", result.Boundary)
	} else {
		fmt.Fprintf(output, "Game loop yielded: %d instructions\n", result.RunInstructions)
	}
	fmt.Fprintf(output, "Framebuffer: %dx%d sequence=%d\n", result.Frame.Width, result.Frame.Height, result.Frame.Sequence)
	return nil
}

func printUsage(output io.Writer) {
	fmt.Fprintln(output, "usage:")
	fmt.Fprintln(output, "  j2me-revival inspect <game.jar>")
	fmt.Fprintln(output, "  j2me-revival disasm <game.jar> <method>")
	fmt.Fprintln(output, "  j2me-revival verify <game.jar>")
	fmt.Fprintln(output, "  j2me-revival probe <game.jar>")
	fmt.Fprintln(output, "  j2me-revival compat <game.jar|directory>")
}

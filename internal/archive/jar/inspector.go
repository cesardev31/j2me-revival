package jar

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"path"
	"sort"
	"strings"

	"github.com/j2me-revival/j2me-revival/api"
)

const manifestPath = "META-INF/MANIFEST.MF"

// Inspector reads metadata and resources without executing archive content.
type Inspector struct {
	limits Limits
}

// NewInspector constructs an inspector with conservative resource limits.
func NewInspector() *Inspector {
	return &Inspector{limits: DefaultLimits()}
}

// Inspect validates the archive and returns normalized suite metadata.
func (i *Inspector) Inspect(ctx context.Context, source io.ReaderAt, size int64) (api.GameMetadata, error) {
	archive, err := i.open(source, size)
	if err != nil {
		return api.GameMetadata{}, err
	}
	if err := ctx.Err(); err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorIO, "inspect jar", err)
	}

	manifestFile, err := uniqueFile(archive, manifestPath)
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "inspect jar", err)
	}
	contents, err := openBounded(manifestFile, i.limits.MaxManifestSize)
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "inspect manifest", err)
	}
	attributes, err := parseManifest(bytes.NewReader(contents), i.limits.MaxManifestSize)
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "parse manifest", err)
	}

	entryName, entryIcon, entryClass, err := parseMIDletEntry(attributes.value("MIDlet-1"))
	if err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "parse MIDlet-1", err)
	}
	if entryClass == "" {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "parse MIDlet-1", fmt.Errorf("main class is empty"))
	}
	if err := validateBinaryName(entryClass); err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "parse MIDlet-1", err)
	}
	classPath := strings.ReplaceAll(entryClass, ".", "/") + ".class"
	if _, err := uniqueFile(archive, classPath); err != nil {
		return api.GameMetadata{}, api.NewError(api.ErrorCorruptPackage, "resolve main class", err)
	}

	name := attributes.value("MIDlet-Name")
	if name == "" {
		name = entryName
	}
	icon := attributes.value("MIDlet-Icon")
	if icon == "" {
		icon = entryIcon
	}

	return api.GameMetadata{
		Name:         name,
		Vendor:       attributes.value("MIDlet-Vendor"),
		Version:      attributes.value("MIDlet-Version"),
		MIDletClass:  entryClass,
		IconPath:     icon,
		RequiredCLDC: attributes.value("MicroEdition-Configuration"),
		RequiredMIDP: attributes.value("MicroEdition-Profile"),
	}, nil
}

// OpenIcon returns a bounded, in-memory icon stream owned by the caller.
func (i *Inspector) OpenIcon(ctx context.Context, source io.ReaderAt, size int64, iconPath string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, api.NewError(api.ErrorIO, "open icon", err)
	}
	normalized, err := normalizeResourcePath(iconPath)
	if err != nil {
		return nil, api.NewError(api.ErrorInvalidArgument, "open icon", err)
	}
	archive, err := i.open(source, size)
	if err != nil {
		return nil, err
	}
	file, err := uniqueFile(archive, normalized)
	if err != nil {
		return nil, api.NewError(api.ErrorCorruptPackage, "open icon", err)
	}
	contents, err := openBounded(file, i.limits.MaxIconSize)
	if err != nil {
		return nil, api.NewError(api.ErrorCorruptPackage, "open icon", err)
	}
	return io.NopCloser(bytes.NewReader(contents)), nil
}

// OpenClass returns the bytes for a validated Java binary class name.
func (i *Inspector) OpenClass(ctx context.Context, source io.ReaderAt, size int64, binaryName string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, api.NewError(api.ErrorIO, "open class", err)
	}
	if err := validateBinaryName(binaryName); err != nil {
		return nil, api.NewError(api.ErrorInvalidArgument, "open class", err)
	}
	archive, err := i.open(source, size)
	if err != nil {
		return nil, err
	}
	classPath := strings.ReplaceAll(binaryName, ".", "/") + ".class"
	file, err := uniqueFile(archive, classPath)
	if err != nil {
		return nil, api.NewError(api.ErrorCorruptPackage, "open class", err)
	}
	contents, err := openBounded(file, i.limits.MaxClassSize)
	if err != nil {
		return nil, api.NewError(api.ErrorCorruptPackage, "open class", err)
	}
	return io.NopCloser(bytes.NewReader(contents)), nil
}

// OpenResource returns one bounded archive resource without extracting it.
func (i *Inspector) OpenResource(ctx context.Context, source io.ReaderAt, size int64, resourcePath string) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, api.NewError(api.ErrorIO, "open resource", err)
	}
	normalized, err := normalizeResourcePath(resourcePath)
	if err != nil {
		return nil, api.NewError(api.ErrorInvalidArgument, "open resource", err)
	}
	archive, err := i.open(source, size)
	if err != nil {
		return nil, err
	}
	var found *zip.File
	for _, file := range archive.File {
		if file.Name != normalized {
			continue
		}
		if found != nil {
			return nil, api.NewError(api.ErrorCorruptPackage, "open resource", fmt.Errorf("duplicate resource %q", normalized))
		}
		found = file
	}
	if found == nil {
		return nil, fmt.Errorf("resource %q: %w", normalized, fs.ErrNotExist)
	}
	contents, err := openBounded(found, i.limits.MaxResourceSize)
	if err != nil {
		return nil, api.NewError(api.ErrorCorruptPackage, "open resource", err)
	}
	return io.NopCloser(bytes.NewReader(contents)), nil
}

// ClassNames lists application classes in deterministic binary-name order.
func (i *Inspector) ClassNames(ctx context.Context, source io.ReaderAt, size int64) ([]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, api.NewError(api.ErrorIO, "list classes", err)
	}
	archive, err := i.open(source, size)
	if err != nil {
		return nil, err
	}
	seen := make(map[string]struct{})
	for _, file := range archive.File {
		if file.FileInfo().IsDir() || !strings.HasSuffix(strings.ToLower(file.Name), ".class") {
			continue
		}
		resource := file.Name[:len(file.Name)-len(".class")]
		if _, err := normalizeResourcePath(resource); err != nil {
			return nil, api.NewError(api.ErrorCorruptPackage, "list classes", err)
		}
		name := strings.ReplaceAll(resource, "/", ".")
		if _, duplicate := seen[name]; duplicate {
			return nil, api.NewError(api.ErrorCorruptPackage, "list classes", fmt.Errorf("duplicate class %q", name))
		}
		seen[name] = struct{}{}
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names, nil
}

func (i *Inspector) open(source io.ReaderAt, size int64) (*zip.Reader, error) {
	if source == nil || size <= 0 {
		return nil, api.NewError(api.ErrorInvalidArgument, "open jar", fmt.Errorf("source and positive size are required"))
	}
	if size > i.limits.MaxArchiveSize {
		return nil, api.NewError(api.ErrorInvalidArgument, "open jar", fmt.Errorf("archive size %d exceeds limit %d", size, i.limits.MaxArchiveSize))
	}
	archive, err := zip.NewReader(source, size)
	if err != nil {
		return nil, api.NewError(api.ErrorCorruptPackage, "open jar", err)
	}
	if len(archive.File) > i.limits.MaxEntries {
		return nil, api.NewError(api.ErrorCorruptPackage, "open jar", fmt.Errorf("archive has %d entries, limit is %d", len(archive.File), i.limits.MaxEntries))
	}
	return archive, nil
}

func uniqueFile(archive *zip.Reader, requested string) (*zip.File, error) {
	var found *zip.File
	for _, file := range archive.File {
		if strings.EqualFold(file.Name, requested) {
			if found != nil {
				return nil, fmt.Errorf("archive contains duplicate entry %q", requested)
			}
			found = file
		}
	}
	if found == nil {
		return nil, fmt.Errorf("archive entry %q not found", requested)
	}
	return found, nil
}

func openBounded(file *zip.File, maximumSize int64) ([]byte, error) {
	if file.FileInfo().IsDir() {
		return nil, fmt.Errorf("entry %q is a directory", file.Name)
	}
	if file.UncompressedSize64 > uint64(maximumSize) {
		return nil, fmt.Errorf("entry %q exceeds %d bytes", file.Name, maximumSize)
	}
	reader, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", file.Name, err)
	}
	defer reader.Close()
	contents, err := io.ReadAll(io.LimitReader(reader, maximumSize+1))
	if err != nil {
		return nil, fmt.Errorf("read %q: %w", file.Name, err)
	}
	if int64(len(contents)) > maximumSize {
		return nil, fmt.Errorf("entry %q exceeds %d bytes", file.Name, maximumSize)
	}
	return contents, nil
}

func normalizeResourcePath(resourcePath string) (string, error) {
	trimmed := strings.TrimSpace(strings.TrimPrefix(resourcePath, "/"))
	cleaned := path.Clean(trimmed)
	if cleaned == "." || cleaned == "" || cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return "", fmt.Errorf("invalid resource path %q", resourcePath)
	}
	return cleaned, nil
}

func validateBinaryName(name string) error {
	if strings.ContainsAny(name, "/\\") || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return fmt.Errorf("invalid main class name %q", name)
	}
	for _, segment := range strings.Split(name, ".") {
		if segment == "" || segment == ".." {
			return fmt.Errorf("invalid main class name %q", name)
		}
	}
	return nil
}

var _ Reader = (*Inspector)(nil)

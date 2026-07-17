package jar

import (
	"encoding/csv"
	"fmt"
	"io"
	"strings"
)

type manifest map[string]string

func parseManifest(reader io.Reader, maximumSize int64) (manifest, error) {
	contents, err := io.ReadAll(io.LimitReader(reader, maximumSize+1))
	if err != nil {
		return nil, fmt.Errorf("read manifest: %w", err)
	}
	if int64(len(contents)) > maximumSize {
		return nil, fmt.Errorf("manifest exceeds %d bytes", maximumSize)
	}

	lines := strings.Split(strings.ReplaceAll(string(contents), "\r\n", "\n"), "\n")
	attributes := make(manifest)
	previousKey := ""
	for lineNumber, line := range lines {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			break // Only main-section attributes describe the MIDlet suite.
		}
		if strings.HasPrefix(line, " ") {
			if previousKey == "" {
				return nil, fmt.Errorf("line %d continues no attribute", lineNumber+1)
			}
			attributes[previousKey] += strings.TrimPrefix(line, " ")
			continue
		}

		separator := strings.IndexByte(line, ':')
		if separator <= 0 {
			return nil, fmt.Errorf("line %d is not an attribute", lineNumber+1)
		}
		key := strings.ToLower(strings.TrimSpace(line[:separator]))
		if key == "" {
			return nil, fmt.Errorf("line %d has an empty attribute name", lineNumber+1)
		}
		if _, duplicate := attributes[key]; duplicate {
			return nil, fmt.Errorf("line %d duplicates attribute %q", lineNumber+1, key)
		}
		attributes[key] = strings.TrimSpace(line[separator+1:])
		previousKey = key
	}
	return attributes, nil
}

func (m manifest) value(name string) string {
	return strings.TrimSpace(m[strings.ToLower(name)])
}

func parseMIDletEntry(value string) (name, icon, class string, err error) {
	parser := csv.NewReader(strings.NewReader(value))
	parser.FieldsPerRecord = -1
	parser.TrimLeadingSpace = true
	fields, err := parser.Read()
	if err != nil {
		return "", "", "", fmt.Errorf("parse MIDlet entry: %w", err)
	}
	if len(fields) < 3 {
		return "", "", "", fmt.Errorf("MIDlet entry has %d fields, want at least 3", len(fields))
	}
	return strings.TrimSpace(fields[0]), strings.TrimSpace(fields[1]), strings.TrimSpace(fields[2]), nil
}

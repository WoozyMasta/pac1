// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pak1

import (
	"fmt"
	"path"
	"strings"
	"unicode"
)

// NormalizePath converts an archive path to canonical slash-separated form.
func NormalizePath(raw string) string {
	raw = normalizePathForMatching(raw)
	raw = strings.TrimPrefix(raw, "/")
	raw = path.Clean("/" + raw)
	raw = strings.TrimPrefix(raw, "/")
	if raw == "." {
		return ""
	}

	return strings.TrimSuffix(raw, "/")
}

// normalizePathForMatching normalizes user/input paths for matcher use.
func normalizePathForMatching(pathValue string) string {
	pathValue = strings.TrimSpace(pathValue)
	pathValue = strings.ReplaceAll(pathValue, `\`, `/`)
	pathValue = strings.TrimPrefix(pathValue, "./")
	return pathValue
}

// normalizeArchiveEntryPath converts input path to canonical archive form.
func normalizeArchiveEntryPath(raw string) (string, error) {
	normalizedPath := NormalizePath(raw)
	if normalizedPath == "" {
		return "", fmt.Errorf("%w: %q", ErrInvalidEntryPath, raw)
	}

	return normalizedPath, nil
}

// normalizeExtractEntryPath normalizes entry path and rejects absolute/traversal inputs.
func normalizeExtractEntryPath(entryPath string) (string, error) {
	raw := strings.TrimSpace(entryPath)
	if raw == "" {
		return "", ErrInvalidExtractPath
	}

	if strings.ContainsRune(raw, 0) {
		return "", ErrInvalidExtractPath
	}

	if strings.HasPrefix(raw, `/`) || strings.HasPrefix(raw, `\`) {
		return "", ErrInvalidExtractPath
	}

	raw = strings.ReplaceAll(raw, `\`, `/`)
	if hasWindowsAbsDrivePrefix(raw) {
		return "", ErrInvalidExtractPath
	}

	parts := strings.Split(raw, `/`)
	cleanParts := make([]string, 0, len(parts))
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			return "", ErrInvalidExtractPath
		default:
			cleanParts = append(cleanParts, part)
		}
	}

	if len(cleanParts) == 0 {
		return "", ErrInvalidExtractPath
	}

	return strings.Join(cleanParts, `/`), nil
}

// sanitizeExtractPath rewrites path segments to filesystem-safe names.
func sanitizeExtractPath(entryPath string) (string, error) {
	normalizedPath, err := normalizeExtractEntryPath(entryPath)
	if err != nil {
		return "", err
	}

	parts := strings.Split(normalizedPath, "/")
	for i := range parts {
		parts[i] = sanitizeExtractSegment(parts[i])
	}

	return strings.Join(parts, "/"), nil
}

// sanitizeExtractSegment rewrites one path segment into deterministic safe form.
func sanitizeExtractSegment(segment string) string {
	if segment == "" {
		return "_"
	}

	segment = strings.TrimSpace(segment)
	if segment == "" {
		return "_"
	}

	segment = strings.TrimRight(segment, ". ")
	if segment == "" {
		segment = "_"
	}

	var b strings.Builder
	b.Grow(len(segment))
	for _, r := range segment {
		if r < 32 || unicode.IsControl(r) {
			b.WriteByte('_')
			continue
		}

		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			b.WriteRune(r)
		}
	}

	out := b.String()
	if out == "" {
		out = "_"
	}

	if isWindowsReservedName(out) {
		out = "_" + out
	}

	return out
}

// isWindowsReservedName reports whether basename is reserved on Windows.
func isWindowsReservedName(name string) bool {
	base := strings.ToUpper(strings.TrimSpace(name))
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	case "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9":
		return true
	case "LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

// hasWindowsAbsDrivePrefix reports whether path starts with drive-root prefix like C:/.
func hasWindowsAbsDrivePrefix(pathValue string) bool {
	if len(pathValue) < 3 {
		return false
	}

	return isASCIIAlpha(pathValue[0]) && pathValue[1] == ':' && pathValue[2] == '/'
}

// isASCIIAlpha reports whether byte is ASCII latin letter.
func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"fmt"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
)

// EntrySourceInfo binds one entry to concrete archive path in a multi-pack set.
type EntrySourceInfo struct {
	// ArchivePath is source archive path where Entry was resolved.
	ArchivePath string `json:"archive_path" yaml:"archive_path"`
	// Entry is resolved entry metadata.
	Entry EntryInfo `json:"entry" yaml:"entry"`
}

// ListEntriesSet merges entries from several archives in given order.
// If the same normalized path appears multiple times, later archive wins.
func ListEntriesSet(paths []string) ([]EntrySourceInfo, error) {
	return ListEntriesSetWithOptions(paths, ReaderOptions{})
}

// ListEntriesSetWithOptions merges entries from archives with reader options.
// If the same normalized path appears multiple times, later archive wins.
func ListEntriesSetWithOptions(paths []string, opts ReaderOptions) ([]EntrySourceInfo, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: empty archive set", ErrInvalidEntryPath)
	}

	state := make(map[string]EntrySourceInfo, 1024)
	for _, archivePath := range paths {
		reader, err := OpenWithOptions(archivePath, opts)
		if err != nil {
			return nil, fmt.Errorf("open archive %s: %w", archivePath, err)
		}

		reader.ForEachEntry(func(entry EntryInfo) bool {
			key := strings.ToLower(NormalizePath(entry.Path))
			if key == "" {
				return true
			}

			state[key] = EntrySourceInfo{
				ArchivePath: archivePath,
				Entry:       entry,
			}
			return true
		})

		if closeErr := reader.Close(); closeErr != nil {
			return nil, fmt.Errorf("close archive %s: %w", archivePath, closeErr)
		}
	}

	out := make([]EntrySourceInfo, 0, len(state))
	for _, value := range state {
		out = append(out, value)
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].Entry.Path < out[j].Entry.Path
	})

	return out, nil
}

// ListSeriesEntries resolves archive series paths and returns merged entries.
func ListSeriesEntries(basePath string) ([]EntrySourceInfo, error) {
	return ListSeriesEntriesWithOptions(basePath, ReaderOptions{})
}

// ListSeriesEntriesWithOptions resolves archive series paths and returns merged entries.
func ListSeriesEntriesWithOptions(basePath string, opts ReaderOptions) ([]EntrySourceInfo, error) {
	paths, err := ResolveSeriesPaths(basePath)
	if err != nil {
		return nil, err
	}

	return ListEntriesSetWithOptions(paths, opts)
}

// ResolveSeriesPaths expands "name.pak" to [name.pak, name001.pak, name002.pak, ...].
// Existing siblings with exactly three decimal digits are appended in numeric order.
func ResolveSeriesPaths(basePath string) ([]string, error) {
	basePath = strings.TrimSpace(basePath)
	if basePath == "" {
		return nil, ErrInvalidEntryPath
	}

	dir := filepath.Dir(basePath)
	fileName := filepath.Base(basePath)
	ext := filepath.Ext(fileName)
	baseName := strings.TrimSuffix(fileName, ext)
	if baseName == "" || ext == "" {
		return []string{basePath}, nil
	}

	pattern := filepath.Join(dir, baseName+"[0-9][0-9][0-9]"+ext)
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, fmt.Errorf("resolve series glob: %w", err)
	}

	type suffixPath struct {
		path   string
		suffix int
	}

	suffixes := make([]suffixPath, 0, len(matches))
	for _, pathValue := range matches {
		matchName := filepath.Base(pathValue)
		matchExt := filepath.Ext(matchName)
		matchBase := strings.TrimSuffix(matchName, matchExt)
		if !strings.EqualFold(matchExt, ext) {
			continue
		}

		if !strings.HasPrefix(strings.ToLower(matchBase), strings.ToLower(baseName)) {
			continue
		}

		rawSuffix := matchBase[len(baseName):]
		if len(rawSuffix) != 3 {
			continue
		}

		suffix, parseErr := strconv.Atoi(rawSuffix)
		if parseErr != nil {
			continue
		}

		suffixes = append(suffixes, suffixPath{
			suffix: suffix,
			path:   pathValue,
		})
	}

	sort.Slice(suffixes, func(i, j int) bool {
		return suffixes[i].suffix < suffixes[j].suffix
	})

	out := make([]string, 0, 1+len(suffixes))
	out = append(out, basePath)
	for _, value := range suffixes {
		out = append(out, value.path)
	}

	return out, nil
}

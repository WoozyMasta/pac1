// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pac1

import "strings"

// filterEntriesBySize keeps entries with logical size >= threshold.
func filterEntriesBySize(entries []EntryInfo, minOriginal uint32) []EntryInfo {
	if minOriginal == 0 {
		return entries
	}

	out := make([]EntryInfo, 0, len(entries))
	for i := range entries {
		entry := entries[i]
		if entry.LogicalSize() < minOriginal {
			continue
		}

		out = append(out, entry)
	}

	return out
}

// filterEntriesByPrefix keeps entries under prefix or exact match.
func filterEntriesByPrefix(entries []EntryInfo, prefix string) []EntryInfo {
	prefix = NormalizePath(prefix)
	if prefix == "" {
		return entries
	}

	prefixWithSlash := prefix + "/"
	out := make([]EntryInfo, 0, len(entries))
	for i := range entries {
		entryPath := NormalizePath(entries[i].Path)
		if entryPath == prefix || strings.HasPrefix(entryPath, prefixWithSlash) {
			out = append(out, entries[i])
		}
	}

	return out
}

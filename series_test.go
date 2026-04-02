// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pak1

import (
	"context"
	"path/filepath"
	"testing"
)

// TestResolveSeriesPaths validates deterministic base+suffix expansion.
func TestResolveSeriesPaths(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	basePath := filepath.Join(tmpDir, "data.pak")
	chunk1 := filepath.Join(tmpDir, "data001.pak")
	chunk10 := filepath.Join(tmpDir, "data010.pak")

	createNamedTestArchive(t, basePath, []Input{
		inputFromBytes("a.txt", []byte("a")),
	})
	createNamedTestArchive(t, chunk10, []Input{
		inputFromBytes("b.txt", []byte("b")),
	})
	createNamedTestArchive(t, chunk1, []Input{
		inputFromBytes("c.txt", []byte("c")),
	})

	paths, err := ResolveSeriesPaths(basePath)
	if err != nil {
		t.Fatalf("ResolveSeriesPaths: %v", err)
	}

	if len(paths) != 3 {
		t.Fatalf("paths len = %d, want 3", len(paths))
	}

	if paths[0] != basePath {
		t.Fatalf("paths[0] = %q, want %q", paths[0], basePath)
	}

	if paths[1] != chunk1 || paths[2] != chunk10 {
		t.Fatalf("paths order = %v, want [%q %q %q]", paths, basePath, chunk1, chunk10)
	}
}

// TestListEntriesSet_MergeLatest validates duplicate-path winner from later archives.
func TestListEntriesSet_MergeLatest(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	basePath := filepath.Join(tmpDir, "data.pak")
	chunk1 := filepath.Join(tmpDir, "data001.pak")

	createNamedTestArchive(t, basePath, []Input{
		inputFromBytes("a.txt", []byte("base-a")),
		inputFromBytes("base.txt", []byte("base-only")),
	})
	createNamedTestArchive(t, chunk1, []Input{
		inputFromBytes("a.txt", []byte("chunk-a")),
		inputFromBytes("chunk.txt", []byte("chunk-only")),
	})

	entries, err := ListEntriesSet([]string{basePath, chunk1})
	if err != nil {
		t.Fatalf("ListEntriesSet: %v", err)
	}

	if len(entries) != 3 {
		t.Fatalf("entries len = %d, want 3", len(entries))
	}

	var (
		foundA bool
	)

	for i := range entries {
		if NormalizePath(entries[i].Entry.Path) != "a.txt" {
			continue
		}

		foundA = true
		if entries[i].ArchivePath != chunk1 {
			t.Fatalf("a.txt source = %q, want %q", entries[i].ArchivePath, chunk1)
		}
	}

	if !foundA {
		t.Fatal("a.txt entry not found")
	}
}

// createNamedTestArchive writes one archive at explicit path.
func createNamedTestArchive(t *testing.T, pathValue string, inputs []Input) {
	t.Helper()

	if _, err := PackFile(context.Background(), pathValue, inputs, PackOptions{}); err != nil {
		t.Fatalf("PackFile(%s): %v", pathValue, err)
	}
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"context"
	"testing"
)

// TestOpenWithOptions_PrefixAndSizeFilters validates reader-side entry filtering.
func TestOpenWithOptions_PrefixAndSizeFilters(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchive(t, []Input{
		inputFromBytes("a/small.txt", []byte("1234")),
		inputFromBytes("a/big.txt", make([]byte, 64)),
		inputFromBytes("b/other.txt", make([]byte, 128)),
	})

	reader, err := OpenWithOptions(pakPath, ReaderOptions{
		EntryPathPrefix:      "a",
		MinEntryOriginalSize: 16,
	})
	if err != nil {
		t.Fatalf("OpenWithOptions: %v", err)
	}
	defer func() {
		_ = reader.Close()
	}()

	entries := reader.Entries()
	if len(entries) != 1 {
		t.Fatalf("entries len = %d, want 1", len(entries))
	}

	if NormalizePath(entries[0].Path) != "a/big.txt" {
		t.Fatalf("entry path = %q, want a/big.txt", entries[0].Path)
	}
}

// TestListEntriesFromReaderAtWithOptions validates helper API parity.
func TestListEntriesFromReaderAtWithOptions(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchive(t, []Input{
		inputFromBytes("c/one.txt", []byte("1111")),
		inputFromBytes("c/two.txt", []byte("22222222")),
	})

	file, size, err := openFileWithSize(pakPath)
	if err != nil {
		t.Fatalf("openFileWithSize: %v", err)
	}

	defer func() {
		_ = file.Close()
	}()

	entries, err := ListEntriesFromReaderAtWithOptions(file, size, ReaderOptions{
		EntryPathPrefix:      "c",
		MinEntryOriginalSize: 8,
	})
	if err != nil {
		t.Fatalf("ListEntriesFromReaderAtWithOptions: %v", err)
	}

	if len(entries) != 1 {
		t.Fatalf("entries len = %d, want 1", len(entries))
	}

	if NormalizePath(entries[0].Path) != "c/two.txt" {
		t.Fatalf("entry path = %q, want c/two.txt", entries[0].Path)
	}
}

// TestReadHeadFromReaderAt validates readerAt metadata helper.
func TestReadHeadFromReaderAt(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchiveWithOptions(t, []Input{
		inputFromBytes("a.txt", []byte("x")),
	}, PackOptions{
		Head: []byte{1, 2, 3, 4, 5},
	})

	file, size, err := openFileWithSize(pakPath)
	if err != nil {
		t.Fatalf("openFileWithSize: %v", err)
	}

	defer func() {
		_ = file.Close()
	}()

	head, err := ReadHeadFromReaderAt(file, size)
	if err != nil {
		t.Fatalf("ReadHeadFromReaderAt: %v", err)
	}

	if len(head) != 5 || head[0] != 1 || head[4] != 5 {
		t.Fatalf("head = %v, want [1 2 3 4 5]", head)
	}
}

// TestCommitFromBackupSync covers commit path with rewritten archive.
func TestCommitFromBackupSync(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchive(t, []Input{
		inputFromBytes("x.txt", []byte("x")),
	})

	editor, err := OpenEditor(pakPath, EditOptions{})
	if err != nil {
		t.Fatalf("OpenEditor: %v", err)
	}

	if err := editor.Add(inputFromBytes("y.txt", []byte("y"))); err != nil {
		t.Fatalf("Add: %v", err)
	}

	if _, err := editor.Commit(context.Background()); err != nil {
		t.Fatalf("Commit: %v", err)
	}
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pak1

import (
	"bytes"
	"context"
	"errors"
	"io"
	"path/filepath"
	"testing"

	"github.com/woozymasta/pathrules"
)

// TestEditorCommit_AddReplaceDeleteDir validates staged edit flow.
func TestEditorCommit_AddReplaceDeleteDir(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchive(t, []Input{
		inputFromBytes("a.txt", []byte("old-a")),
		inputFromBytes("dir/sub/b.txt", []byte("old-b")),
	})

	editor, err := OpenEditor(pakPath, EditOptions{BackupKeep: 1})
	if err != nil {
		t.Fatalf("OpenEditor: %v", err)
	}

	if err := editor.Replace(inputFromBytes("a.txt", []byte("new-a"))); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	if err := editor.Add(inputFromBytes("new/new.txt", []byte("new-file"))); err != nil {
		t.Fatalf("Add: %v", err)
	}

	if err := editor.DeleteDir("dir/sub"); err != nil {
		t.Fatalf("DeleteDir: %v", err)
	}

	if _, err := editor.Commit(context.Background()); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	reader, err := Open(pakPath)
	if err != nil {
		t.Fatalf("Open edited archive: %v", err)
	}
	defer func() {
		_ = reader.Close()
	}()

	if _, err := reader.ReadEntry("dir/sub/b.txt"); !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("ReadEntry deleted path = %v, want ErrEntryNotFound", err)
	}

	gotA, err := reader.ReadEntry("a.txt")
	if err != nil {
		t.Fatalf("ReadEntry a.txt: %v", err)
	}

	if !bytes.Equal(gotA, []byte("new-a")) {
		t.Fatalf("a.txt = %q, want %q", gotA, []byte("new-a"))
	}

	gotNew, err := reader.ReadEntry("new/new.txt")
	if err != nil {
		t.Fatalf("ReadEntry new/new.txt: %v", err)
	}

	if !bytes.Equal(gotNew, []byte("new-file")) {
		t.Fatalf("new/new.txt = %q, want %q", gotNew, []byte("new-file"))
	}
}

// TestEditorCommit_ReplaceMissingRollback validates rollback on failed commit.
func TestEditorCommit_ReplaceMissingRollback(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchive(t, []Input{
		inputFromBytes("a.txt", []byte("initial-a")),
	})

	editor, err := OpenEditor(pakPath, EditOptions{BackupKeep: 0})
	if err != nil {
		t.Fatalf("OpenEditor: %v", err)
	}

	if err := editor.Replace(inputFromBytes("missing.txt", []byte("x"))); err != nil {
		t.Fatalf("Replace stage: %v", err)
	}

	_, err = editor.Commit(context.Background())
	if !errors.Is(err, ErrEntryNotFound) {
		t.Fatalf("Commit err = %v, want ErrEntryNotFound", err)
	}

	reader, err := Open(pakPath)
	if err != nil {
		t.Fatalf("Open after failed commit: %v", err)
	}
	defer func() {
		_ = reader.Close()
	}()

	got, err := reader.ReadEntry("a.txt")
	if err != nil {
		t.Fatalf("ReadEntry a.txt after rollback: %v", err)
	}

	if !bytes.Equal(got, []byte("initial-a")) {
		t.Fatalf("a.txt after rollback = %q, want %q", got, []byte("initial-a"))
	}
}

// TestEditorCommit_PreservesUntouchedCompressedPayload validates raw-copy path for untouched entries.
func TestEditorCommit_PreservesUntouchedCompressedPayload(t *testing.T) {
	t.Parallel()

	pakPath := createTestArchiveWithOptions(t, []Input{
		inputFromBytes("keep.txt", bytes.Repeat([]byte("z"), 4096)),
		inputFromBytes("change.bin", []byte("old-value")),
	}, PackOptions{
		Compress: pathrulesInclude("*.txt"),
	})

	beforeReader, err := Open(pakPath)
	if err != nil {
		t.Fatalf("Open before: %v", err)
	}

	keepBefore := findEntryByPath(beforeReader.Entries(), "keep.txt")
	if keepBefore == nil {
		t.Fatal("keep.txt entry missing before edit")
	}

	beforeRaw, err := beforeReader.ReadRawEntry("keep.txt")
	if err != nil {
		t.Fatalf("ReadRawEntry before: %v", err)
	}

	_ = beforeReader.Close()

	editor, err := OpenEditor(pakPath, EditOptions{BackupKeep: 1})
	if err != nil {
		t.Fatalf("OpenEditor: %v", err)
	}

	if err := editor.Replace(inputFromBytes("change.bin", []byte("new-value"))); err != nil {
		t.Fatalf("Replace: %v", err)
	}

	if _, err := editor.Commit(context.Background()); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	afterReader, err := Open(pakPath)
	if err != nil {
		t.Fatalf("Open after: %v", err)
	}
	defer func() {
		_ = afterReader.Close()
	}()

	keepAfter := findEntryByPath(afterReader.Entries(), "keep.txt")
	if keepAfter == nil {
		t.Fatal("keep.txt entry missing after edit")
	}

	if keepAfter.CompressionType != keepBefore.CompressionType {
		t.Fatalf("compression type changed: got %v, want %v", keepAfter.CompressionType, keepBefore.CompressionType)
	}

	afterRaw, err := afterReader.ReadRawEntry("keep.txt")
	if err != nil {
		t.Fatalf("ReadRawEntry after: %v", err)
	}

	if !bytes.Equal(afterRaw, beforeRaw) {
		t.Fatal("untouched compressed payload bytes changed")
	}
}

// inputFromBytes builds deterministic test Input from in-memory bytes.
func inputFromBytes(path string, payload []byte) Input {
	data := append([]byte(nil), payload...)
	return Input{
		Path:     path,
		SizeHint: int64(len(data)),
		Open: func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(data)), nil
		},
	}
}

// createTestArchive writes one temporary .pak file from given inputs.
func createTestArchive(t *testing.T, inputs []Input) string {
	t.Helper()

	return createTestArchiveWithOptions(t, inputs, PackOptions{})
}

// createTestArchiveWithOptions writes one temporary .pak file with explicit pack options.
func createTestArchiveWithOptions(t *testing.T, inputs []Input, opts PackOptions) string {
	t.Helper()

	tmpDir := t.TempDir()
	pakPath := filepath.Join(tmpDir, "test.pak")
	if _, err := PackFile(context.Background(), pakPath, inputs, opts); err != nil {
		t.Fatalf("PackFile: %v", err)
	}

	return pakPath
}

// findEntryByPath resolves one entry by normalized path.
func findEntryByPath(entries []EntryInfo, pathValue string) *EntryInfo {
	want := NormalizePath(pathValue)
	for i := range entries {
		if NormalizePath(entries[i].Path) == want {
			return &entries[i]
		}
	}

	return nil
}

// pathrulesInclude builds include rules for test convenience.
func pathrulesInclude(patterns ...string) []pathrules.Rule {
	out := make([]pathrules.Rule, 0, len(patterns))
	for _, pattern := range patterns {
		out = append(out, pathrules.Rule{
			Action:  pathrules.ActionInclude,
			Pattern: pattern,
		})
	}

	return out
}

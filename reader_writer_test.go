// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pac1

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/woozymasta/pathrules"
)

// TestPackRoundTrip validates pack/open/read flow on mixed payloads.
func TestPackRoundTrip(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	pakPath := filepath.Join(tmpDir, "test.pak")

	inputs := []Input{
		{
			Path: "a.txt",
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader([]byte("hello"))), nil
			},
			SizeHint: 5,
		},
		{
			Path: "dir/zero.bin",
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(nil)), nil
			},
			SizeHint: 0,
		},
		{
			Path: "dir/z.txt",
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(bytes.Repeat([]byte("z"), 8192))), nil
			},
			SizeHint: 8192,
		},
	}

	result, err := PackFile(context.Background(), pakPath, inputs, PackOptions{
		Compress: []pathrules.Rule{
			{Action: pathrules.ActionInclude, Pattern: "*.txt"},
		},
	})
	if err != nil {
		t.Fatalf("PackFile: %v", err)
	}

	if result.WrittenEntries != 3 {
		t.Fatalf("WrittenEntries = %d, want 3", result.WrittenEntries)
	}

	reader, err := Open(pakPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		_ = reader.Close()
	}()

	entries := reader.Entries()
	if len(entries) != 3 {
		t.Fatalf("entries len = %d, want 3", len(entries))
	}

	got, err := reader.ReadEntry("a.txt")
	if err != nil {
		t.Fatalf("ReadEntry a.txt: %v", err)
	}

	if string(got) != "hello" {
		t.Fatalf("a.txt = %q, want hello", got)
	}

	got, err = reader.ReadEntry("dir/zero.bin")
	if err != nil {
		t.Fatalf("ReadEntry zero: %v", err)
	}

	if len(got) != 0 {
		t.Fatalf("zero entry len = %d, want 0", len(got))
	}

	raw, err := reader.ReadRawEntry("dir/z.txt")
	if err != nil {
		t.Fatalf("ReadRawEntry z.txt: %v", err)
	}

	logical, err := reader.ReadEntry("dir/z.txt")
	if err != nil {
		t.Fatalf("ReadEntry z.txt: %v", err)
	}

	if len(raw) >= len(logical) {
		// Compression may be skipped if not profitable, but this payload should compress.
		t.Fatalf("expected compressed raw payload (%d) smaller than logical (%d)", len(raw), len(logical))
	}
}

// TestOpenRejectsBadHeader validates FORM/PAC1 header checks.
func TestOpenRejectsBadHeader(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	path := filepath.Join(tmpDir, "bad.pak")
	if err := os.WriteFile(path, []byte("not-a-pak"), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}

	_, err := Open(path)
	if err == nil {
		t.Fatal("Open bad header: expected error, got nil")
	}
}

// TestPackPersistsEntryModTime validates Input.ModTime roundtrip to FILE metadata.
func TestPackPersistsEntryModTime(t *testing.T) {
	t.Parallel()

	tmpDir := t.TempDir()
	pakPath := filepath.Join(tmpDir, "modtime.pak")
	expected := time.Date(2024, 5, 20, 8, 42, 8, 0, time.UTC)

	_, err := PackFile(context.Background(), pakPath, []Input{
		{
			Path:    "a.txt",
			ModTime: expected,
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader([]byte("hello"))), nil
			},
			SizeHint: 5,
		},
	}, PackOptions{})
	if err != nil {
		t.Fatalf("PackFile: %v", err)
	}

	reader, err := Open(pakPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() {
		_ = reader.Close()
	}()

	entries := reader.Entries()
	if len(entries) != 1 {
		t.Fatalf("entries len = %d, want 1", len(entries))
	}

	if got := entries[0].ModTime.UTC(); !got.Equal(expected) {
		t.Fatalf("entry mod_time = %s, want %s", got, expected)
	}
}

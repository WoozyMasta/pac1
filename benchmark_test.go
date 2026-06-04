// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pac1

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/woozymasta/pathrules"
)

// BenchmarkOpenParse measures archive open + parse cost.
func BenchmarkOpenParse(b *testing.B) {
	pakPath := createBenchmarkArchive(b)

	b.ResetTimer()
	for b.Loop() {
		r, err := Open(pakPath)
		if err != nil {
			b.Fatalf("Open: %v", err)
		}

		_ = r.EntryCount()
		if closeErr := r.Close(); closeErr != nil {
			b.Fatalf("Close: %v", closeErr)
		}
	}
}

// BenchmarkOpenParseMemory measures parse cost without filesystem open/stat/close overhead.
func BenchmarkOpenParseMemory(b *testing.B) {
	archiveBytes := createBenchmarkArchiveBytes(b)

	b.ResetTimer()
	for b.Loop() {
		readerAt := bytes.NewReader(archiveBytes)
		r, err := NewReaderFromReaderAt(readerAt, int64(len(archiveBytes)))
		if err != nil {
			b.Fatalf("NewReaderFromReaderAt: %v", err)
		}

		_ = r.EntryCount()
	}
}

// BenchmarkReadEntry measures single-entry read (decompress path).
func BenchmarkReadEntry(b *testing.B) {
	pakPath := createBenchmarkArchive(b)
	r, err := Open(pakPath)
	if err != nil {
		b.Fatalf("Open: %v", err)
	}

	defer func() {
		_ = r.Close()
	}()

	target := "dir/sub/file-0001.txt"
	b.ResetTimer()
	for b.Loop() {
		data, readErr := r.ReadEntry(target)
		if readErr != nil {
			b.Fatalf("ReadEntry: %v", readErr)
		}

		if len(data) == 0 {
			b.Fatal("ReadEntry returned empty payload")
		}
	}
}

// BenchmarkExtract measures extract of full archive to fresh directories.
func BenchmarkExtract(b *testing.B) {
	pakPath := createBenchmarkArchive(b)
	r, err := Open(pakPath)
	if err != nil {
		b.Fatalf("Open: %v", err)
	}

	defer func() {
		_ = r.Close()
	}()

	root := b.TempDir()
	iter := 0

	b.ResetTimer()
	for b.Loop() {
		out := filepath.Join(root, fmt.Sprintf("iter-%d", iter))
		if err := r.Extract(context.Background(), out, ExtractOptions{MaxWorkers: 2}); err != nil {
			b.Fatalf("Extract: %v", err)
		}

		iter++
	}
}

// BenchmarkPack measures pack write flow on repeated input set.
func BenchmarkPack(b *testing.B) {
	inputs := makeBenchmarkInputs(256, 4096)
	root := b.TempDir()
	iter := 0

	b.ResetTimer()
	for b.Loop() {
		outPath := filepath.Join(root, fmt.Sprintf("bench-%d.pak", iter))
		_, err := PackFile(context.Background(), outPath, inputs, PackOptions{
			Compress: []pathrules.Rule{
				{Action: pathrules.ActionInclude, Pattern: "*.txt"},
			},
		})
		if err != nil {
			b.Fatalf("PackFile: %v", err)
		}

		iter++
	}
}

// BenchmarkPackMemory measures pack cost to in-memory writer without fsync/disk overhead.
func BenchmarkPackMemory(b *testing.B) {
	inputs := makeBenchmarkInputs(256, 4096)
	writer := &memoryWriteSeeker{
		buf: make([]byte, 0, 4*1024*1024),
	}

	b.ResetTimer()
	for b.Loop() {
		writer.Reset()
		if _, err := Pack(context.Background(), writer, inputs, PackOptions{
			Compress: []pathrules.Rule{
				{Action: pathrules.ActionInclude, Pattern: "*.txt"},
			},
		}); err != nil {
			b.Fatalf("Pack: %v", err)
		}
	}
}

// BenchmarkEditorCommit measures transactional add/replace/delete rewrite path.
func BenchmarkEditorCommit(b *testing.B) {
	root := b.TempDir()
	basePath := filepath.Join(root, "base.pak")
	inputs := makeBenchmarkInputs(256, 4096)
	if _, err := PackFile(context.Background(), basePath, inputs, PackOptions{}); err != nil {
		b.Fatalf("PackFile fixture: %v", err)
	}

	b.ResetTimer()
	iter := 0
	for b.Loop() {
		iterPath := filepath.Join(root, fmt.Sprintf("edit-%d.pak", iter))
		if copyErr := copyFile(basePath, iterPath); copyErr != nil {
			b.Fatalf("copy fixture: %v", copyErr)
		}

		editor, err := OpenEditor(iterPath, EditOptions{
			PackOptions: PackOptions{
				Compress: []pathrules.Rule{
					{Action: pathrules.ActionInclude, Pattern: "*.txt"},
				},
			},
			BackupKeep: 0,
		})
		if err != nil {
			b.Fatalf("OpenEditor: %v", err)
		}

		if err := editor.Replace(inputFromBytes("dir/sub/file-0001.txt", []byte("replace-me"))); err != nil {
			b.Fatalf("Replace: %v", err)
		}

		if err := editor.Add(inputFromBytes("new/new.txt", []byte("new-data"))); err != nil {
			b.Fatalf("Add: %v", err)
		}

		if err := editor.Delete("dir/sub/file-0002.txt"); err != nil {
			b.Fatalf("Delete: %v", err)
		}

		if _, err := editor.Commit(context.Background()); err != nil {
			b.Fatalf("Commit: %v", err)
		}

		iter++
	}
}

// createBenchmarkArchive creates one stable archive used by read/extract benchmarks.
func createBenchmarkArchive(b *testing.B) string {
	b.Helper()

	path := filepath.Join(b.TempDir(), "bench.pak")
	inputs := makeBenchmarkInputs(256, 4096)
	_, err := PackFile(context.Background(), path, inputs, PackOptions{
		Compress: []pathrules.Rule{
			{Action: pathrules.ActionInclude, Pattern: "*.txt"},
		},
	})
	if err != nil {
		b.Fatalf("PackFile benchmark fixture: %v", err)
	}

	return path
}

// createBenchmarkArchiveBytes creates stable in-memory archive for memory benchmarks.
func createBenchmarkArchiveBytes(b *testing.B) []byte {
	b.Helper()

	inputs := makeBenchmarkInputs(256, 4096)
	writer := &memoryWriteSeeker{
		buf: make([]byte, 0, 4*1024*1024),
	}

	if _, err := Pack(context.Background(), writer, inputs, PackOptions{
		Compress: []pathrules.Rule{
			{Action: pathrules.ActionInclude, Pattern: "*.txt"},
		},
	}); err != nil {
		b.Fatalf("Pack benchmark fixture bytes: %v", err)
	}

	return append([]byte(nil), writer.Bytes()...)
}

// makeBenchmarkInputs builds deterministic in-memory input set.
func makeBenchmarkInputs(count int, size int) []Input {
	base := bytes.Repeat([]byte("abcd"), (size/4)+1)[:size]
	inputs := make([]Input, 0, count)
	for i := range count {
		name := fmt.Sprintf("dir/sub/file-%04d.txt", i)
		payload := append([]byte(nil), base...)
		inputs = append(inputs, Input{
			Path:     name,
			SizeHint: int64(len(payload)),
			Open: func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(payload)), nil
			},
		})
	}

	return inputs
}

// copyFile copies one file preserving bytes.
func copyFile(src string, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}

	defer func() {
		_ = in.Close()
	}()

	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}

	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}

	if err := out.Close(); err != nil {
		return err
	}

	return nil
}

// memoryWriteSeeker is a growable in-memory io.WriteSeeker.
type memoryWriteSeeker struct {
	// buf stores written bytes.
	buf []byte
	// offset is current write cursor.
	offset int64
}

// Write writes bytes at current cursor and advances cursor.
func (m *memoryWriteSeeker) Write(p []byte) (int, error) {
	if m == nil {
		return 0, errors.New("memoryWriteSeeker is nil")
	}

	if m.offset < 0 {
		return 0, errors.New("negative offset")
	}

	start := int(m.offset)
	end := start + len(p)
	if end < start {
		return 0, errors.New("offset overflow")
	}

	if end > len(m.buf) {
		if start > len(m.buf) {
			gap := start - len(m.buf)
			m.buf = append(m.buf, make([]byte, gap)...)
		}

		m.buf = append(m.buf, make([]byte, end-len(m.buf))...)
	}

	copy(m.buf[start:end], p)
	m.offset += int64(len(p))
	return len(p), nil
}

// Seek moves write cursor.
func (m *memoryWriteSeeker) Seek(offset int64, whence int) (int64, error) {
	if m == nil {
		return 0, errors.New("memoryWriteSeeker is nil")
	}

	var next int64
	switch whence {
	case io.SeekStart:
		next = offset
	case io.SeekCurrent:
		next = m.offset + offset
	case io.SeekEnd:
		next = int64(len(m.buf)) + offset
	default:
		return 0, errors.New("invalid whence")
	}

	if next < 0 {
		return 0, errors.New("negative position")
	}

	m.offset = next
	return m.offset, nil
}

// Bytes returns current backing data.
func (m *memoryWriteSeeker) Bytes() []byte {
	if m == nil {
		return nil
	}

	return m.buf
}

// Reset clears buffer and rewinds cursor.
func (m *memoryWriteSeeker) Reset() {
	if m == nil {
		return
	}

	m.buf = m.buf[:0]
	m.offset = 0
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"fmt"
	"io"
	"os"
)

// ListEntries opens archive, parses FILE tree, and returns entries.
func ListEntries(path string) ([]EntryInfo, error) {
	file, size, err := openFileWithSize(path)
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = file.Close()
	}()

	reader, err := NewReaderFromReaderAt(file, size)
	if err != nil {
		return nil, err
	}

	return reader.Entries(), nil
}

// ListEntriesWithOptions opens archive with explicit options and returns entries.
func ListEntriesWithOptions(path string, opts ReaderOptions) ([]EntryInfo, error) {
	file, size, err := openFileWithSize(path)
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = file.Close()
	}()

	reader, err := NewReaderFromReaderAtWithOptions(file, size, opts)
	if err != nil {
		return nil, err
	}

	return reader.Entries(), nil
}

// ReadHead opens archive and returns raw HEAD chunk payload.
func ReadHead(path string) ([]byte, error) {
	file, size, err := openFileWithSize(path)
	if err != nil {
		return nil, err
	}

	defer func() {
		_ = file.Close()
	}()

	reader, err := NewReaderFromReaderAt(file, size)
	if err != nil {
		return nil, err
	}

	return reader.Head(), nil
}

// ReadHeadFromReaderAt parses archive header and returns raw HEAD chunk payload.
func ReadHeadFromReaderAt(ra io.ReaderAt, size int64) ([]byte, error) {
	reader, err := NewReaderFromReaderAt(ra, size)
	if err != nil {
		return nil, err
	}

	return reader.Head(), nil
}

// ListEntriesFromReaderAt parses archive and returns entries.
func ListEntriesFromReaderAt(ra io.ReaderAt, size int64) ([]EntryInfo, error) {
	reader, err := NewReaderFromReaderAt(ra, size)
	if err != nil {
		return nil, err
	}

	return reader.Entries(), nil
}

// ListEntriesFromReaderAtWithOptions parses archive with explicit options and returns entries.
func ListEntriesFromReaderAtWithOptions(ra io.ReaderAt, size int64, opts ReaderOptions) ([]EntryInfo, error) {
	reader, err := NewReaderFromReaderAtWithOptions(ra, size, opts)
	if err != nil {
		return nil, err
	}

	return reader.Entries(), nil
}

// openFileWithSize opens file and returns handle + size.
func openFileWithSize(path string) (*os.File, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, fmt.Errorf("open PAK: %w", err)
	}

	info, err := file.Stat()
	if err != nil {
		_ = file.Close()
		return nil, 0, fmt.Errorf("stat PAK: %w", err)
	}

	return file, info.Size(), nil
}

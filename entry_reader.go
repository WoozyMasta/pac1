// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"strings"
)

// nopCloser wraps a reader with no-op Close method.
type nopCloser struct {
	io.Reader
}

// Close closes nopCloser (no-op).
func (nopCloser) Close() error {
	return nil
}

// findEntryByName resolves one entry by normalized path.
func (r *Reader) findEntryByName(name string) *EntryInfo {
	key := strings.ToLower(NormalizePath(name))
	if key == "" {
		return nil
	}

	return r.index[key]
}

// openEntryByInfo opens entry payload stream for resolved metadata.
func (r *Reader) openEntryByInfo(info *EntryInfo, rawPayload bool, name string) (io.ReadCloser, error) {
	if info == nil {
		return nil, fmt.Errorf("%w: %s", ErrEntryNotFound, name)
	}

	if info.CompressedSize == 0 {
		// Zero-size entries are valid and yield empty payload.
		return nopCloser{Reader: bytes.NewReader(nil)}, nil
	}

	sr := io.NewSectionReader(r.ra, int64(info.Offset), int64(info.CompressedSize))
	if rawPayload {
		return nopCloser{Reader: sr}, nil
	}

	switch info.CompressionType {
	case CompressionNone:
		return nopCloser{Reader: sr}, nil
	case CompressionZlib:
		zr, err := zlib.NewReader(sr)
		if err != nil {
			return nil, fmt.Errorf("decompress entry %s: %w", name, err)
		}

		return zr, nil
	default:
		if r.opts.RawOnUnknownCompression {
			return nopCloser{Reader: sr}, nil
		}

		return nil, fmt.Errorf(
			"%w: entry %s compression=0x%X",
			ErrUnsupportedCompression,
			name,
			uint32(info.CompressionType),
		)
	}
}

// OpenEntry opens named entry and returns logical payload stream.
func (r *Reader) OpenEntry(name string) (io.ReadCloser, error) {
	if r == nil || r.ra == nil {
		return nil, ErrNilReader
	}

	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}

	return r.openEntryByInfo(r.findEntryByName(name), false, name)
}

// OpenRawEntry opens named entry and returns stored payload stream without decompression.
func (r *Reader) OpenRawEntry(name string) (io.ReadCloser, error) {
	if r == nil || r.ra == nil {
		return nil, ErrNilReader
	}

	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}

	return r.openEntryByInfo(r.findEntryByName(name), true, name)
}

// OpenEntryInfo opens entry payload stream by already resolved metadata.
func (r *Reader) OpenEntryInfo(info EntryInfo) (io.ReadCloser, error) {
	if r == nil || r.ra == nil {
		return nil, ErrNilReader
	}

	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}

	name := info.Path
	if name == "" {
		name = "<unknown>"
	}

	return r.openEntryByInfo(&info, false, name)
}

// OpenRawEntryInfo opens raw entry payload stream by already resolved metadata.
func (r *Reader) OpenRawEntryInfo(info EntryInfo) (io.ReadCloser, error) {
	if r == nil || r.ra == nil {
		return nil, ErrNilReader
	}

	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return nil, ErrClosed
	}

	name := info.Path
	if name == "" {
		name = "<unknown>"
	}

	return r.openEntryByInfo(&info, true, name)
}

// ReadEntry reads full logical entry content into memory.
func (r *Reader) ReadEntry(name string) ([]byte, error) {
	rc, err := r.OpenEntry(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()

	return io.ReadAll(rc)
}

// ReadRawEntry reads full stored entry payload into memory.
func (r *Reader) ReadRawEntry(name string) ([]byte, error) {
	rc, err := r.OpenRawEntry(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rc.Close() }()

	return io.ReadAll(rc)
}

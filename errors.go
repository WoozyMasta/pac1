// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pak1

import "errors"

// Sentinel errors for PAK operations. Use errors.Is in callers.
var (
	// ErrInvalidRDB means file is missing or has invalid FORM/RDBC layout.
	ErrInvalidRDB = errors.New("invalid RDB file: missing or bad FORM/RDBC header")
	// ErrInvalidHeader means the file is missing or has an invalid FORM/PAC1 header.
	ErrInvalidHeader = errors.New("invalid PAK file: missing or bad FORM/PAC1 header")
	// ErrInvalidChunk means one or more IFF chunks are malformed.
	ErrInvalidChunk = errors.New("invalid PAK chunk")
	// ErrMissingDataChunk means DATA chunk is required but not found.
	ErrMissingDataChunk = errors.New("missing DATA chunk")
	// ErrMissingFileChunk means FILE chunk is required but not found.
	ErrMissingFileChunk = errors.New("missing FILE chunk")
	// ErrNilReader means the reader is nil.
	ErrNilReader = errors.New("reader is nil")
	// ErrNilWriter means the writer is nil.
	ErrNilWriter = errors.New("writer is nil")
	// ErrReaderAtRequired means operation requires io.ReaderAt support.
	ErrReaderAtRequired = errors.New("readerAt is required")
	// ErrClosed means reader/resource is already closed.
	ErrClosed = errors.New("reader or resource already closed")
	// ErrEntryNotFound means archive entry path is not present.
	ErrEntryNotFound = errors.New("entry not found")
	// ErrInvalidEntryPath means one of input paths is empty or invalid after normalization.
	ErrInvalidEntryPath = errors.New("invalid entry path")
	// ErrDuplicateEntryPath means two entries resolve to the same logical path.
	ErrDuplicateEntryPath = errors.New("duplicate entry path")
	// ErrUnsupportedCompression means entry uses unknown or unsupported compression type.
	ErrUnsupportedCompression = errors.New("unsupported compression type")
	// ErrInvalidEntryOffset means entry payload offset/length is outside DATA chunk bounds.
	ErrInvalidEntryOffset = errors.New("invalid entry offset")
	// ErrInvalidExtractPath means archive entry path is invalid for extraction destination.
	ErrInvalidExtractPath = errors.New("invalid extract path")
	// ErrExtractPathOutsideRoot means resolved extraction path escapes destination root.
	ErrExtractPathOutsideRoot = errors.New("extract path escapes destination root")
	// ErrEmptyInputs means pack operation got no inputs.
	ErrEmptyInputs = errors.New("no inputs provided for pack")
	// ErrSizeOverflow means value exceeds uint32 or supported file format limit.
	ErrSizeOverflow = errors.New("size exceeds PAK format limits")
	// ErrInvalidCompressPattern means one or more compression rules are invalid.
	ErrInvalidCompressPattern = errors.New("invalid compress rules")
)

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"io"
	"time"

	"github.com/woozymasta/pathrules"
)

// FileExtension is the PAK file extension.
const FileExtension = ".pak"

// PAK container constants.
const (
	pakFormMagic  = "FORM"
	pakFormType   = "PAC1"
	chunkTypeHead = "HEAD"
	chunkTypeData = "DATA"
	chunkTypeFile = "FILE"
	headSizeV1    = 28
	maxPAKData    = 1 << 32
)

// Default packer tuning values.
const (
	DefaultWriteBuffer     = 16 * 1024 * 1024
	DefaultMinCompressSize = 512
	DefaultMaxCompressSize = 16 * 1024 * 1024
)

// CompressionType is entry compression marker from FILE metadata.
type CompressionType uint32

// Supported compression type values.
const (
	// CompressionNone means raw, uncompressed payload.
	CompressionNone CompressionType = 0
	// CompressionZlib means zlib/deflate payload.
	CompressionZlib CompressionType = 0x106
)

// ChunkInfo describes one top-level IFF chunk.
type ChunkInfo struct {
	// Type is four-character chunk id, for example DATA.
	Type string `json:"type" yaml:"type"`
	// Length is chunk body size in bytes.
	Length uint32 `json:"length" yaml:"length"`
	// Offset is absolute file offset where chunk header starts.
	Offset int64 `json:"offset" yaml:"offset"`
}

// EntryInfo describes one file entry from FILE tree.
type EntryInfo struct {
	// ModTime is per-entry modification time from FILE metadata.
	// Stored in archive as uint32 little-endian Unix seconds.
	ModTime time.Time `json:"mod_time,omitzero" yaml:"mod_time,omitzero"`
	// Path is canonical archive path, slash-separated.
	Path string `json:"path" yaml:"path"`
	// Offset is absolute payload offset in .pak file.
	Offset uint32 `json:"offset" yaml:"offset"`
	// CompressedSize is stored payload length in bytes.
	CompressedSize uint32 `json:"compressed_size" yaml:"compressed_size"`
	// OriginalSize is uncompressed payload length for compressed entries.
	OriginalSize uint32 `json:"original_size,omitempty" yaml:"original_size,omitempty"`
	// CompressionType is entry compression marker.
	CompressionType CompressionType `json:"compression_type,omitempty" yaml:"compression_type,omitempty"`
	// Unknown1 is first 4-byte opaque metadata field from FILE node.
	Unknown1 [4]byte `json:"unknown1,omitempty" yaml:"unknown1,omitempty"`
}

// IsCompressed reports whether entry payload must be decompressed.
func (e EntryInfo) IsCompressed() bool {
	return e.CompressionType == CompressionZlib && e.CompressedSize > 0
}

// LogicalSize returns original size for compressed entries, otherwise stored size.
func (e EntryInfo) LogicalSize() uint32 {
	if e.IsCompressed() && e.OriginalSize > 0 {
		return e.OriginalSize
	}

	return e.CompressedSize
}

// Input describes one source stream to be packed into archive.
type Input struct {
	// ModTime is optional source timestamp written to FILE metadata.
	ModTime time.Time `json:"mod_time" yaml:"mod_time"`
	// Open returns raw source payload stream.
	Open func() (io.ReadCloser, error) `json:"-" yaml:"-"`
	// Path is destination path inside archive.
	Path string `json:"path" yaml:"path"`
	// SizeHint is expected source size in bytes (zero when unknown).
	SizeHint int64 `json:"size_hint,omitempty" yaml:"size_hint,omitempty"`
}

// PackEntryProgress contains one completed entry write event from pack flow.
type PackEntryProgress struct {
	// Path is entry path written to archive.
	Path string `json:"path" yaml:"path"`
	// Offset is payload offset in resulting archive.
	Offset uint32 `json:"offset" yaml:"offset"`
	// CompressedSize is stored payload size in bytes.
	CompressedSize uint32 `json:"compressed_size" yaml:"compressed_size"`
	// OriginalSize is original source size for compressed payload entries.
	OriginalSize uint32 `json:"original_size,omitempty" yaml:"original_size,omitempty"`
	// CompressionType is stored compression marker.
	CompressionType CompressionType `json:"compression_type,omitempty" yaml:"compression_type,omitempty"`
	// CompressionCandidate reports whether compression path was selected.
	CompressionCandidate bool `json:"compression_candidate,omitempty" yaml:"compression_candidate,omitempty"`
	// Compressed reports whether compressed payload was actually written.
	Compressed bool `json:"compressed,omitempty" yaml:"compressed,omitempty"`
}

// PackOptions configures pack behavior.
type PackOptions struct {
	// OnEntryDone is called after one entry is fully written.
	OnEntryDone func(entry PackEntryProgress) `json:"-" yaml:"-"`
	// Head stores opaque HEAD chunk payload. Empty means default header is used.
	Head []byte `json:"head,omitempty" yaml:"head,omitempty"`
	// Compress defines ordered path rules for compression candidate selection.
	Compress []pathrules.Rule `json:"compress,omitempty" yaml:"compress,omitempty"`
	// CompressMatcherOptions controls compression path rule matching.
	CompressMatcherOptions pathrules.MatcherOptions `json:"compress_matcher_options,omitzero" yaml:"compress_matcher_options,omitzero"`
	// WriterBufferSize is buffered writer size in bytes.
	WriterBufferSize int `json:"writer_buffer_size,omitempty" yaml:"writer_buffer_size,omitempty"`
	// MinCompressSize disables compression for smaller entries.
	MinCompressSize uint32 `json:"min_compress_size,omitempty" yaml:"min_compress_size,omitempty"`
	// MaxCompressSize disables compression for larger entries.
	MaxCompressSize uint32 `json:"max_compress_size,omitempty" yaml:"max_compress_size,omitempty"`
}

// PackResult contains pack output statistics.
type PackResult struct {
	// WrittenEntries is number of entries written to archive.
	WrittenEntries int `json:"written_entries" yaml:"written_entries"`
	// DataSize is DATA chunk body length in bytes.
	DataSize int64 `json:"data_size" yaml:"data_size"`
	// FileIndexSize is FILE chunk body length in bytes.
	FileIndexSize int64 `json:"file_index_size" yaml:"file_index_size"`
	// RawBytes is total bytes written for uncompressed payload entries.
	RawBytes int64 `json:"raw_bytes,omitempty" yaml:"raw_bytes,omitempty"`
	// CompressedBytes is total bytes written for compressed payload entries.
	CompressedBytes int64 `json:"compressed_bytes,omitempty" yaml:"compressed_bytes,omitempty"`
	// CompressedEntries is number of entries written as compressed payload.
	CompressedEntries int `json:"compressed_entries,omitempty" yaml:"compressed_entries,omitempty"`
	// SkippedCompressionEntries is number of candidates stored raw.
	SkippedCompressionEntries int `json:"skipped_compression_entries,omitempty" yaml:"skipped_compression_entries,omitempty"`
	// Duration is end-to-end pack duration.
	Duration time.Duration `json:"duration,omitempty" yaml:"duration,omitempty"`
}

// EditOptions configures file-based archive edit flow.
type EditOptions struct {
	// PackOptions are applied for added/replaced entries during commit.
	PackOptions PackOptions `json:"pack_options,omitzero" yaml:"pack_options,omitzero"`
	// BackupKeep controls how many backup generations are kept after successful commit.
	// 0 means remove backup, 1 keeps only "<archive>.bak", N keeps ".bak" + ".bak.1..N-1".
	BackupKeep int `json:"backup_keep,omitempty" yaml:"backup_keep,omitempty"`
}

// ReaderOptions configures parse and payload-open behavior.
type ReaderOptions struct {
	// EntryPathPrefix keeps entries under prefix (or exact path match).
	EntryPathPrefix string `json:"entry_path_prefix,omitempty" yaml:"entry_path_prefix,omitempty"`
	// MinEntryOriginalSize keeps entries with logical size >= threshold.
	MinEntryOriginalSize uint32 `json:"min_entry_original_size,omitempty" yaml:"min_entry_original_size,omitempty"`
	// RawOnUnknownCompression returns raw entry payload for unsupported compression.
	RawOnUnknownCompression bool `json:"raw_on_unknown_compression,omitempty" yaml:"raw_on_unknown_compression,omitempty"`
}

// ExtractOptions configures archive extraction behavior.
type ExtractOptions struct {
	// OnEntryDone is called after one entry is fully written to disk.
	OnEntryDone func(entry EntryInfo, written int64, outputPath string) `json:"-" yaml:"-"`
	// Entries limits extraction to selected metadata list; nil means all entries.
	Entries []EntryInfo `json:"-" yaml:"-"`
	// MaxWorkers is number of extraction workers (zero means GOMAXPROCS).
	MaxWorkers int `json:"max_workers,omitempty" yaml:"max_workers,omitempty"`
	// RawNames disables sanitization and uses raw normalized archive names.
	RawNames bool `json:"raw_names,omitempty" yaml:"raw_names,omitempty"`
	// RawPayload skips decompression and writes stored payload bytes.
	RawPayload bool `json:"raw_payload,omitempty" yaml:"raw_payload,omitempty"`
}

// applyDefaults fills zero-valued pack options with defaults.
func (opts *PackOptions) applyDefaults() {
	if opts.WriterBufferSize < 4096 {
		opts.WriterBufferSize = DefaultWriteBuffer
	}

	if opts.MinCompressSize == 0 {
		opts.MinCompressSize = DefaultMinCompressSize
	}

	if opts.MaxCompressSize == 0 || opts.MaxCompressSize <= opts.MinCompressSize {
		opts.MaxCompressSize = DefaultMaxCompressSize
	}

	if opts.CompressMatcherOptions == (pathrules.MatcherOptions{}) {
		opts.CompressMatcherOptions = pathrules.MatcherOptions{
			CaseInsensitive: true,
			DefaultAction:   pathrules.ActionExclude,
		}
	}

	if opts.CompressMatcherOptions.DefaultAction == pathrules.ActionUnknown {
		opts.CompressMatcherOptions.DefaultAction = pathrules.ActionExclude
	}
}

// applyDefaults fills zero-valued edit options with defaults.
func (opts *EditOptions) applyDefaults() {
	opts.PackOptions.applyDefaults()
	if opts.BackupKeep < 0 {
		opts.BackupKeep = 0
	}
}

// modTimeFromUnixSeconds decodes uint32 unix-seconds into UTC time.
func modTimeFromUnixSeconds(value uint32) time.Time {
	if value == 0 {
		return time.Time{}
	}

	return time.Unix(int64(value), 0).UTC()
}

// modTimeToUnixSeconds encodes time into uint32 unix-seconds.
func modTimeToUnixSeconds(value time.Time) uint32 {
	if value.IsZero() {
		return 0
	}

	seconds := value.UTC().Unix()
	if seconds <= 0 {
		return 0
	}

	maxUint32 := int64(^uint32(0))
	if seconds > maxUint32 {
		return ^uint32(0)
	}

	return uint32(seconds)
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pac1

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

// zeroReader is stateless EOF reader for resetting pooled bufio.Reader.
type zeroReader struct{}

// Read always returns EOF.
func (zeroReader) Read(_ []byte) (int, error) {
	return 0, io.EOF
}

var (
	// pooledReaderResetSource is shared reset source for pooled readers.
	pooledReaderResetSource io.Reader = zeroReader{}
	// fileTreeReaderPool reuses FILE-chunk buffered readers between parse calls.
	fileTreeReaderPool = sync.Pool{
		New: func() any {
			return bufio.NewReaderSize(pooledReaderResetSource, 64*1024)
		},
	}
)

// Reader provides read-only access to parsed PAC1 archive.
type Reader struct {
	// ra is random access source used for payload reads.
	ra io.ReaderAt
	// file is set when Reader owns an *os.File opened via Open.
	file *os.File
	// index maps normalized (lowercase) entry path to entry pointer.
	index map[string]*EntryInfo
	// opts stores parse/open behavior flags.
	opts ReaderOptions
	// chunks keeps parsed top-level IFF chunk metadata.
	chunks []ChunkInfo
	// head keeps raw HEAD chunk body.
	head []byte
	// entries keeps parsed immutable FILE entries.
	entries []EntryInfo
	// size is total source size in bytes.
	size int64
	// dataOffset is absolute DATA payload start offset.
	dataOffset int64
	// mu guards close state and close operation.
	mu sync.Mutex
	// dataLength is DATA payload size in bytes.
	dataLength uint32
	// closed reports whether Close was already called.
	closed bool
}

// Open opens PAC1 file by path and parses chunk/index structures.
func Open(path string) (*Reader, error) {
	return OpenWithOptions(path, ReaderOptions{})
}

// OpenWithOptions opens PAC1 file by path and parses chunk/index structures with options.
func OpenWithOptions(path string, opts ReaderOptions) (*Reader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open PAK: %w", err)
	}

	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("stat PAK: %w", err)
	}

	r, err := NewReaderFromReaderAtWithOptions(f, fi.Size(), opts)
	if err != nil {
		_ = f.Close()
		return nil, err
	}

	r.file = f
	return r, nil
}

// NewReaderFromReaderAt parses PAC1 from existing ReaderAt and known size.
func NewReaderFromReaderAt(ra io.ReaderAt, size int64) (*Reader, error) {
	return NewReaderFromReaderAtWithOptions(ra, size, ReaderOptions{})
}

// NewReaderFromReaderAtWithOptions parses PAC1 from existing ReaderAt and known size with options.
func NewReaderFromReaderAtWithOptions(ra io.ReaderAt, size int64, opts ReaderOptions) (*Reader, error) {
	r := &Reader{
		ra:   ra,
		size: size,
		opts: opts,
	}

	if err := r.parse(); err != nil {
		return nil, err
	}

	return r, nil
}

// Entries returns copy of parsed entries.
func (r *Reader) Entries() []EntryInfo {
	if r == nil {
		return nil
	}

	out := make([]EntryInfo, len(r.entries))
	copy(out, r.entries)
	return out
}

// EntryCount returns number of parsed entries without copying metadata slice.
func (r *Reader) EntryCount() int {
	if r == nil {
		return 0
	}

	return len(r.entries)
}

// EntryAt returns one parsed entry by index.
func (r *Reader) EntryAt(index int) (EntryInfo, bool) {
	if r == nil || index < 0 || index >= len(r.entries) {
		return EntryInfo{}, false
	}

	return r.entries[index], true
}

// ForEachEntry iterates parsed entries in source order until callback returns false.
func (r *Reader) ForEachEntry(callback func(entry EntryInfo) bool) {
	if r == nil || callback == nil {
		return
	}

	for i := range r.entries {
		if !callback(r.entries[i]) {
			return
		}
	}
}

// Chunks returns parsed top-level chunks in source order.
func (r *Reader) Chunks() []ChunkInfo {
	if r == nil {
		return nil
	}

	out := make([]ChunkInfo, len(r.chunks))
	copy(out, r.chunks)
	return out
}

// Head returns copy of raw HEAD chunk body.
func (r *Reader) Head() []byte {
	if r == nil {
		return nil
	}

	out := make([]byte, len(r.head))
	copy(out, r.head)
	return out
}

// Close closes underlying file when Reader owns it.
func (r *Reader) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.closed {
		return nil
	}

	r.closed = true
	if r.file != nil {
		return r.file.Close()
	}

	return nil
}

// parse reads FORM header, chunk table, and FILE tree.
func (r *Reader) parse() error {
	if r.ra == nil {
		return ErrNilReader
	}

	if r.size < 12 {
		return ErrInvalidHeader
	}

	hdr := make([]byte, 12)
	if _, err := r.ra.ReadAt(hdr, 0); err != nil {
		return fmt.Errorf("read FORM header: %w", err)
	}

	if string(hdr[0:4]) != pakFormMagic || string(hdr[8:12]) != pakFormType {
		return ErrInvalidHeader
	}

	declaredLen := binary.BigEndian.Uint32(hdr[4:8])
	if int64(declaredLen)+8 > r.size {
		return fmt.Errorf("%w: FORM length exceeds file size", ErrInvalidHeader)
	}

	var (
		headFound bool
		dataFound bool
		fileFound bool
	)

	offset := int64(12)
	for offset+8 <= r.size {
		chunkHdr := make([]byte, 8)
		if _, err := r.ra.ReadAt(chunkHdr, offset); err != nil {
			return fmt.Errorf("read chunk header at %d: %w", offset, err)
		}

		chunkType := string(chunkHdr[0:4])
		chunkLen := binary.BigEndian.Uint32(chunkHdr[4:8])
		bodyOffset := offset + 8
		bodyEnd := bodyOffset + int64(chunkLen)
		if bodyEnd < bodyOffset || bodyEnd > r.size {
			return fmt.Errorf("%w: chunk %s exceeds file size", ErrInvalidChunk, chunkType)
		}

		r.chunks = append(r.chunks, ChunkInfo{
			Type:   chunkType,
			Length: chunkLen,
			Offset: offset,
		})

		switch chunkType {
		case chunkTypeHead:
			headFound = true
			r.head = make([]byte, chunkLen)
			if _, err := r.ra.ReadAt(r.head, bodyOffset); err != nil {
				return fmt.Errorf("read HEAD chunk: %w", err)
			}
		case chunkTypeData:
			if !dataFound {
				dataFound = true
				r.dataOffset = bodyOffset
				r.dataLength = chunkLen
			}
		case chunkTypeFile:
			if !fileFound {
				fileFound = true
				if err := r.parseFileChunk(bodyOffset, int64(chunkLen)); err != nil {
					return err
				}
			}
		}

		offset = bodyEnd
	}

	if !headFound {
		return fmt.Errorf("%w: missing HEAD", ErrInvalidChunk)
	}

	if !dataFound {
		return ErrMissingDataChunk
	}

	if !fileFound {
		return ErrMissingFileChunk
	}

	if err := r.validateEntryBounds(); err != nil {
		return err
	}

	r.entries = filterEntriesBySize(r.entries, r.opts.MinEntryOriginalSize)
	r.entries = filterEntriesByPrefix(r.entries, r.opts.EntryPathPrefix)

	r.rebuildIndex()
	return nil
}

// parseFileChunk parses FILE chunk body into flat entries list.
func (r *Reader) parseFileChunk(bodyOffset int64, bodyLen int64) error {
	if bodyLen < 0 || bodyLen > int64(^uint32(0)) {
		return fmt.Errorf("%w: FILE chunk length %d", ErrInvalidChunk, bodyLen)
	}

	sr := io.NewSectionReader(r.ra, bodyOffset, bodyLen)
	br := acquireFileTreeReader(sr)
	defer releaseFileTreeReader(br)

	estimatedEntries := int(bodyLen / 32)
	estimatedEntries = max(estimatedEntries, 128)

	parser := &fileTreeParser{
		reader: br,
	}

	entries := make([]EntryInfo, 0, estimatedEntries)
	if err := parseFileEntryStream(parser, "", &entries); err != nil {
		return fmt.Errorf("parse FILE tree: %w", err)
	}

	remaining := bodyLen - parser.consumed
	if remaining != 0 {
		return fmt.Errorf("%w: FILE chunk has trailing %d bytes", ErrInvalidChunk, remaining)
	}

	r.entries = entries
	return nil
}

// acquireFileTreeReader gets pooled buffered reader and binds it to source.
func acquireFileTreeReader(src io.Reader) *bufio.Reader {
	br := fileTreeReaderPool.Get().(*bufio.Reader) //nolint:forcetypeassert // pool contains only *bufio.Reader
	br.Reset(src)
	return br
}

// releaseFileTreeReader resets buffered reader and returns it to pool.
func releaseFileTreeReader(br *bufio.Reader) {
	if br == nil {
		return
	}

	br.Reset(pooledReaderResetSource)
	fileTreeReaderPool.Put(br)
}

// fileTreeParser wraps buffered FILE chunk reader and tracks logical consumed bytes.
type fileTreeParser struct {
	// reader is buffered stream over FILE chunk body.
	reader *bufio.Reader
	// consumed is logical consumed byte count from FILE body.
	consumed int64
}

// readByte reads one byte and increments consumed counter.
func (p *fileTreeParser) readByte() (byte, error) {
	value, err := p.reader.ReadByte()
	if err != nil {
		return 0, err
	}

	p.consumed++
	return value, nil
}

// readExact reads exactly len(dst) bytes and increments consumed counter.
func (p *fileTreeParser) readExact(dst []byte) error {
	if len(dst) == 0 {
		return nil
	}

	if _, err := io.ReadFull(p.reader, dst); err != nil {
		return err
	}

	p.consumed += int64(len(dst))
	return nil
}

// parseFileEntryStream parses one recursive FILE tree node and appends flat file entries.
func parseFileEntryStream(parser *fileTreeParser, basePath string, out *[]EntryInfo) error {
	entryType, err := parser.readByte()
	if err != nil {
		return fmt.Errorf("%w: read entry type: %w", ErrInvalidChunk, err)
	}

	nameLen, err := parser.readByte()
	if err != nil {
		return fmt.Errorf("%w: read entry name length: %w", ErrInvalidChunk, err)
	}

	var nameBuffer [255]byte
	if err := parser.readExact(nameBuffer[:nameLen]); err != nil {
		return fmt.Errorf("%w: read entry name: %w", ErrInvalidChunk, err)
	}

	name := string(nameBuffer[:nameLen])
	currentPath := joinArchivePath(basePath, name)

	switch entryType {
	case 0:
		var childCount uint32
		childCountBytes := [4]byte{}
		if err := parser.readExact(childCountBytes[:]); err != nil {
			return fmt.Errorf("%w: read directory child_count: %w", ErrInvalidChunk, err)
		}

		childCount = binary.LittleEndian.Uint32(childCountBytes[:])

		for i := uint32(0); i < childCount; i++ {
			if err := parseFileEntryStream(parser, currentPath, out); err != nil {
				return err
			}
		}

		return nil
	case 1:
		var (
			offset         uint32
			compressedSize uint32
			originalSize   uint32
			unknown1       [4]byte
			compressionRaw uint32
			modTimeRaw     uint32
		)

		offsetBytes := [4]byte{}
		if err := parser.readExact(offsetBytes[:]); err != nil {
			return fmt.Errorf("%w: read file offset: %w", ErrInvalidChunk, err)
		}
		offset = binary.LittleEndian.Uint32(offsetBytes[:])

		compressedBytes := [4]byte{}
		if err := parser.readExact(compressedBytes[:]); err != nil {
			return fmt.Errorf("%w: read file compressed size: %w", ErrInvalidChunk, err)
		}
		compressedSize = binary.LittleEndian.Uint32(compressedBytes[:])

		originalBytes := [4]byte{}
		if err := parser.readExact(originalBytes[:]); err != nil {
			return fmt.Errorf("%w: read file original size: %w", ErrInvalidChunk, err)
		}
		originalSize = binary.LittleEndian.Uint32(originalBytes[:])

		if err := parser.readExact(unknown1[:]); err != nil {
			return fmt.Errorf("%w: read file unknown1: %w", ErrInvalidChunk, err)
		}

		compressionBytes := [4]byte{}
		if err := parser.readExact(compressionBytes[:]); err != nil {
			return fmt.Errorf("%w: read file compression type: %w", ErrInvalidChunk, err)
		}
		compressionRaw = binary.BigEndian.Uint32(compressionBytes[:])

		modTimeBytes := [4]byte{}
		if err := parser.readExact(modTimeBytes[:]); err != nil {
			return fmt.Errorf("%w: read file mod_time: %w", ErrInvalidChunk, err)
		}
		modTimeRaw = binary.LittleEndian.Uint32(modTimeBytes[:])

		normalizedPath, normalizeErr := normalizeArchiveEntryPath(currentPath)
		if normalizeErr != nil {
			return normalizeErr
		}

		*out = append(*out, EntryInfo{
			Path:            normalizedPath,
			Offset:          offset,
			CompressedSize:  compressedSize,
			OriginalSize:    originalSize,
			Unknown1:        unknown1,
			CompressionType: CompressionType(compressionRaw),
			ModTime:         modTimeFromUnixSeconds(modTimeRaw),
		})

		return nil
	default:
		return fmt.Errorf("%w: unknown entry type %d", ErrInvalidChunk, entryType)
	}
}

// joinArchivePath joins parent and current entry names using slash separator.
func joinArchivePath(basePath string, name string) string {
	switch {
	case basePath == "":
		return name
	case name == "":
		return basePath
	default:
		return basePath + "/" + name
	}
}

// validateEntryBounds validates that all entry payload ranges lie inside DATA body.
func (r *Reader) validateEntryBounds() error {
	dataStart := r.dataOffset
	dataEnd := r.dataOffset + int64(r.dataLength)
	for i := range r.entries {
		entry := r.entries[i]
		if entry.CompressedSize == 0 {
			// Zero-sized entries are treated as valid empty logical files.
			continue
		}

		start := int64(entry.Offset)
		end := start + int64(entry.CompressedSize)
		if start < dataStart || end > dataEnd || end < start {
			return fmt.Errorf(
				"%w: entry %s offset=%d size=%d outside DATA [%d..%d)",
				ErrInvalidEntryOffset,
				entry.Path,
				entry.Offset,
				entry.CompressedSize,
				dataStart,
				dataEnd,
			)
		}
	}

	return nil
}

// rebuildIndex rebuilds normalized case-insensitive path lookup map.
func (r *Reader) rebuildIndex() {
	idx := make(map[string]*EntryInfo, len(r.entries))
	for i := range r.entries {
		key := strings.ToLower(r.entries[i].Path)
		if key == "" {
			continue
		}

		idx[key] = &r.entries[i]
	}

	r.index = idx
}

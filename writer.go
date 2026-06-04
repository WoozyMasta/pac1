// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
)

var (
	// defaultPackWriterPool reuses default-sized buffered writers between Pack calls.
	defaultPackWriterPool = sync.Pool{
		New: func() any {
			return bufio.NewWriterSize(io.Discard, DefaultWriteBuffer)
		},
	}
	// rawPayloadBufferPool reuses temporary payload buffers for candidate compression path.
	rawPayloadBufferPool = sync.Pool{
		New: func() any {
			return &bytes.Buffer{}
		},
	}
)

// Pack writes PAC1 archive to output from provided inputs.
func Pack(ctx context.Context, out io.WriteSeeker, inputs []Input, opts PackOptions) (*PackResult, error) {
	if len(inputs) == 0 {
		return nil, ErrEmptyInputs
	}

	opts.applyDefaults()
	rewritePlan, err := preparePackRewritePlan(inputs)
	if err != nil {
		return nil, err
	}

	return rewriteArchive(ctx, out, nil, rewritePlan, opts)
}

// rewriteArchive is shared writer core for pack and editor flows.
func rewriteArchive(
	ctx context.Context,
	out io.WriteSeeker,
	src io.ReaderAt,
	rewritePlan []rewriteEntry,
	opts PackOptions,
) (*PackResult, error) {
	startedAt := time.Now()
	if out == nil {
		return nil, ErrNilWriter
	}

	if ctx == nil {
		ctx = context.Background()
	}

	compressMatcher, err := newCompressMatcher(opts.Compress, opts.CompressMatcherOptions)
	if err != nil {
		return nil, err
	}

	w, releaseWriter := acquirePackWriter(out, opts.WriterBufferSize)
	defer releaseWriter()

	// FORM header: magic + length placeholder + type.
	if _, err := w.WriteString(pakFormMagic); err != nil {
		return nil, fmt.Errorf("write FORM magic: %w", err)
	}

	if err := binary.Write(w, binary.BigEndian, uint32(0)); err != nil {
		return nil, fmt.Errorf("write FORM length placeholder: %w", err)
	}

	if _, err := w.WriteString(pakFormType); err != nil {
		return nil, fmt.Errorf("write FORM type: %w", err)
	}

	// HEAD chunk with default payload if caller did not provide one.
	head := opts.Head
	if len(head) == 0 {
		head = defaultHeadPayload()
	}

	if _, err := w.WriteString(chunkTypeHead); err != nil {
		return nil, fmt.Errorf("write HEAD type: %w", err)
	}

	headSize, err := checkedU32FromLen(len(head), "HEAD length")
	if err != nil {
		return nil, err
	}

	if err := writeU32BE(w, headSize); err != nil {
		return nil, fmt.Errorf("write HEAD length: %w", err)
	}

	if _, err := w.Write(head); err != nil {
		return nil, fmt.Errorf("write HEAD payload: %w", err)
	}

	// DATA chunk with length placeholder.
	if _, err := w.WriteString(chunkTypeData); err != nil {
		return nil, fmt.Errorf("write DATA type: %w", err)
	}

	if err := w.Flush(); err != nil {
		return nil, fmt.Errorf("flush before DATA length offset: %w", err)
	}

	dataLengthOffset, err := out.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, fmt.Errorf("seek DATA length offset: %w", err)
	}

	if err := binary.Write(w, binary.BigEndian, uint32(0)); err != nil {
		return nil, fmt.Errorf("write DATA length placeholder: %w", err)
	}

	if err := w.Flush(); err != nil {
		return nil, fmt.Errorf("flush header chunks: %w", err)
	}

	dataStart, err := out.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, fmt.Errorf("seek DATA start: %w", err)
	}

	if dataStart > maxPAKData {
		return nil, fmt.Errorf("%w: data start offset %d", ErrSizeOverflow, dataStart)
	}

	currentOffset := uint32(dataStart) //nolint:gosec // bounded by maxPAKData check above
	entries := make([]EntryInfo, 0, len(rewritePlan))
	var (
		rawBytes                  int64
		compressedBytes           int64
		compressedEntries         int
		skippedCompressionEntries int
	)

	copyBuf := make([]byte, 64*1024)

	for _, item := range rewritePlan {
		if err := ctx.Err(); err != nil {
			return nil, err
		}

		var record packWriteRecord
		switch {
		case item.source != nil:
			if src == nil {
				return nil, ErrNilReader
			}

			record, err = writeSourcePayload(w, src, item.path, *item.source, currentOffset, copyBuf)
			if err != nil {
				return nil, err
			}
		case item.input != nil:
			record, err = writePackEntryPayload(w, *item.input, opts, compressMatcher, currentOffset, copyBuf)
			if err != nil {
				return nil, err
			}
		default:
			return nil, fmt.Errorf("%w: rewrite item %q has neither source nor input", ErrInvalidChunk, item.path)
		}

		entry := EntryInfo{
			Path:            item.path,
			Offset:          currentOffset,
			CompressedSize:  record.compressedSize,
			OriginalSize:    record.originalSize,
			Unknown1:        record.unknown1,
			CompressionType: record.compressionType,
			ModTime:         record.modTime,
		}
		entries = append(entries, entry)

		if record.compressionType == CompressionZlib {
			compressedEntries++
			compressedBytes += int64(record.compressedSize)
		} else {
			rawBytes += int64(record.compressedSize)
		}

		if record.compressionCandidate && record.compressionType != CompressionZlib {
			skippedCompressionEntries++
		}

		if opts.OnEntryDone != nil {
			opts.OnEntryDone(PackEntryProgress{
				Path:                 item.path,
				Offset:               currentOffset,
				CompressedSize:       record.compressedSize,
				OriginalSize:         record.originalSize,
				CompressionType:      record.compressionType,
				CompressionCandidate: record.compressionCandidate,
				Compressed:           record.compressionType == CompressionZlib,
			})
		}

		currentOffset += record.compressedSize
	}

	if err := w.Flush(); err != nil {
		return nil, fmt.Errorf("flush DATA payload: %w", err)
	}

	fileChunkBody, err := buildFileChunkBody(entries)
	if err != nil {
		return nil, err
	}

	// FILE chunk after DATA payload.
	if _, err := w.WriteString(chunkTypeFile); err != nil {
		return nil, fmt.Errorf("write FILE type: %w", err)
	}

	fileChunkSize, err := checkedU32FromLen(len(fileChunkBody), "FILE length")
	if err != nil {
		return nil, err
	}

	if err := writeU32BE(w, fileChunkSize); err != nil {
		return nil, fmt.Errorf("write FILE length: %w", err)
	}

	if _, err := w.Write(fileChunkBody); err != nil {
		return nil, fmt.Errorf("write FILE body: %w", err)
	}

	if err := w.Flush(); err != nil {
		return nil, fmt.Errorf("flush FILE chunk: %w", err)
	}

	finalSize, err := out.Seek(0, io.SeekEnd)
	if err != nil {
		return nil, fmt.Errorf("seek final size: %w", err)
	}

	formLen := finalSize - 8
	if formLen < 0 || formLen > int64(^uint32(0)) {
		return nil, fmt.Errorf("%w: FORM length %d", ErrSizeOverflow, formLen)
	}

	dataLen := int64(currentOffset) - dataStart
	if dataLen < 0 || dataLen > int64(^uint32(0)) {
		return nil, fmt.Errorf("%w: DATA length %d", ErrSizeOverflow, dataLen)
	}

	if _, err := out.Seek(4, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek FORM length patch: %w", err)
	}

	if err := binary.Write(out, binary.BigEndian, uint32(formLen)); err != nil {
		return nil, fmt.Errorf("patch FORM length: %w", err)
	}

	if _, err := out.Seek(dataLengthOffset, io.SeekStart); err != nil {
		return nil, fmt.Errorf("seek DATA length patch: %w", err)
	}

	if err := binary.Write(out, binary.BigEndian, uint32(dataLen)); err != nil {
		return nil, fmt.Errorf("patch DATA length: %w", err)
	}

	return &PackResult{
		WrittenEntries:            len(entries),
		DataSize:                  dataLen,
		FileIndexSize:             int64(len(fileChunkBody)),
		RawBytes:                  rawBytes,
		CompressedBytes:           compressedBytes,
		CompressedEntries:         compressedEntries,
		SkippedCompressionEntries: skippedCompressionEntries,
		Duration:                  time.Since(startedAt),
	}, nil
}

// acquirePackWriter returns buffered writer and release callback for pack flow.
func acquirePackWriter(out io.Writer, size int) (*bufio.Writer, func()) {
	if size == DefaultWriteBuffer {
		w := defaultPackWriterPool.Get().(*bufio.Writer) //nolint:forcetypeassert // pool contains only *bufio.Writer
		w.Reset(out)
		return w, func() {
			w.Reset(io.Discard)
			defaultPackWriterPool.Put(w)
		}
	}

	return bufio.NewWriterSize(out, size), func() {}
}

// PackFile writes PAC1 archive to output path.
func PackFile(ctx context.Context, outPath string, inputs []Input, opts PackOptions) (*PackResult, error) {
	f, err := os.OpenFile(outPath, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create PAK file: %w", err)
	}

	defer func() {
		_ = f.Close()
	}()

	result, err := Pack(ctx, f, inputs, opts)
	if err != nil {
		return nil, err
	}

	if err := f.Sync(); err != nil {
		return nil, fmt.Errorf("sync PAK file: %w", err)
	}

	return result, nil
}

// rewriteEntry stores one source for archive rewrite pass.
type rewriteEntry struct {
	source *EntryInfo
	input  *Input
	path   string
}

// packWriteRecord stores concrete entry values produced during payload write.
type packWriteRecord struct {
	modTime              time.Time
	compressedSize       uint32
	originalSize         uint32
	compressionType      CompressionType
	unknown1             [4]byte
	compressionCandidate bool
}

// preparePackInputs normalizes, validates, and sorts inputs deterministically.
func preparePackRewritePlan(inputs []Input) ([]rewriteEntry, error) {
	out := make([]rewriteEntry, len(inputs))
	for i := range inputs {
		normalizedPath, err := normalizeArchiveEntryPath(inputs[i].Path)
		if err != nil {
			return nil, err
		}

		inputCopy := Input{
			ModTime:  inputs[i].ModTime,
			Open:     inputs[i].Open,
			Path:     normalizedPath,
			SizeHint: inputs[i].SizeHint,
		}

		out[i] = rewriteEntry{
			path:  normalizedPath,
			input: &inputCopy,
		}
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].path < out[j].path
	})

	seen := make(map[string]string, len(out))
	for _, in := range out {
		key := strings.ToLower(in.path)
		if prev, ok := seen[key]; ok {
			return nil, fmt.Errorf("%w: %q conflicts with %q", ErrDuplicateEntryPath, in.path, prev)
		}

		seen[key] = in.path
	}

	return out, nil
}

// writePackEntryPayload writes one entry payload according to compression policy.
func writePackEntryPayload(
	dst io.Writer,
	in Input,
	opts PackOptions,
	matcher *compressMatcher,
	currentOffset uint32,
	copyBuf []byte,
) (packWriteRecord, error) {
	if in.Open == nil {
		return packWriteRecord{}, fmt.Errorf("input %s: Open is nil", in.Path)
	}

	rc, err := in.Open()
	if err != nil {
		return packWriteRecord{}, fmt.Errorf("open input %s: %w", in.Path, err)
	}

	defer func() { _ = rc.Close() }()

	record := packWriteRecord{}
	useCompressionCandidate := matcher != nil && matcher.Match(in.Path)
	record.compressionCandidate = useCompressionCandidate
	record.modTime = in.ModTime

	if !useCompressionCandidate || !shouldCompressBySizeHint(opts, in.SizeHint) {
		written, writeErr := copyPayloadBounded(dst, rc, int64(^uint32(0))-int64(currentOffset), copyBuf)
		if writeErr != nil {
			return packWriteRecord{}, fmt.Errorf("write payload %s: %w", in.Path, writeErr)
		}

		size, sizeErr := checkedDataSize(in.Path, written, currentOffset)
		if sizeErr != nil {
			return packWriteRecord{}, sizeErr
		}

		record.compressedSize = size
		record.originalSize = size
		record.compressionType = CompressionNone
		return record, nil
	}

	// In-memory candidate path: compress and keep zlib only if it is smaller.
	maxEntrySize := int64(^uint32(0)) - int64(currentOffset)
	rawBuffer := rawPayloadBufferPool.Get().(*bytes.Buffer) //nolint:forcetypeassert // pool contains only *bytes.Buffer
	rawBuffer.Reset()
	defer rawPayloadBufferPool.Put(rawBuffer)

	raw, err := readPayloadBoundedIntoBuffer(rawBuffer, rc, maxEntrySize, in.SizeHint, int64(opts.MaxCompressSize), copyBuf)
	if err != nil {
		return packWriteRecord{}, fmt.Errorf("read payload %s: %w", in.Path, err)
	}

	rawSize, sizeErr := checkedDataSize(in.Path, int64(len(raw)), currentOffset)
	if sizeErr != nil {
		return packWriteRecord{}, sizeErr
	}

	if !shouldCompress(opts, matcher, in.Path, rawSize) {
		if _, err := dst.Write(raw); err != nil {
			return packWriteRecord{}, fmt.Errorf("write payload %s: %w", in.Path, err)
		}

		record.compressedSize = rawSize
		record.originalSize = rawSize
		record.compressionType = CompressionNone
		return record, nil
	}

	compressed, err := compressZlib(raw)
	if err != nil {
		return packWriteRecord{}, fmt.Errorf("compress payload %s: %w", in.Path, err)
	}

	if len(compressed) >= len(raw) {
		if _, err := dst.Write(raw); err != nil {
			return packWriteRecord{}, fmt.Errorf("write payload %s: %w", in.Path, err)
		}

		record.compressedSize = rawSize
		record.originalSize = rawSize
		record.compressionType = CompressionNone
		return record, nil
	}

	compressedSize, sizeErr := checkedDataSize(in.Path, int64(len(compressed)), currentOffset)
	if sizeErr != nil {
		return packWriteRecord{}, sizeErr
	}

	if _, err := dst.Write(compressed); err != nil {
		return packWriteRecord{}, fmt.Errorf("write payload %s: %w", in.Path, err)
	}

	record.compressedSize = compressedSize
	record.originalSize = rawSize
	record.compressionType = CompressionZlib
	return record, nil
}

// writeSourcePayload copies already packed payload bytes from source archive.
func writeSourcePayload(
	dst io.Writer,
	src io.ReaderAt,
	pathValue string,
	entry EntryInfo,
	currentOffset uint32,
	copyBuf []byte,
) (packWriteRecord, error) {
	if src == nil {
		return packWriteRecord{}, ErrNilReader
	}

	size := int64(entry.CompressedSize)
	checked, err := checkedDataSize(pathValue, size, currentOffset)
	if err != nil {
		return packWriteRecord{}, err
	}

	section := io.NewSectionReader(src, int64(entry.Offset), size)
	written, err := copyPayloadBounded(dst, section, size, copyBuf)
	if err != nil {
		return packWriteRecord{}, fmt.Errorf("copy source payload %s: %w", pathValue, err)
	}

	if written != size {
		return packWriteRecord{}, fmt.Errorf(
			"copy source payload %s: short read (%d/%d)",
			pathValue,
			written,
			size,
		)
	}

	return packWriteRecord{
		compressedSize:  checked,
		originalSize:    entry.OriginalSize,
		unknown1:        entry.Unknown1,
		compressionType: entry.CompressionType,
		modTime:         entry.ModTime,
	}, nil
}

// shouldCompressBySizeHint reports whether known size hint allows candidate path.
func shouldCompressBySizeHint(opts PackOptions, sizeHint int64) bool {
	if sizeHint <= 0 {
		return false
	}

	return sizeHint >= int64(opts.MinCompressSize) && sizeHint <= int64(opts.MaxCompressSize)
}

// writeU32BE writes one uint32 value in big-endian encoding.
func writeU32BE(dst io.Writer, value uint32) error {
	return binary.Write(dst, binary.BigEndian, value)
}

// defaultHeadPayload returns default HEAD body used for new archives.
func defaultHeadPayload() []byte {
	head := make([]byte, headSizeV1)
	// Most observed Reforger archives use this version prefix.
	head[0] = 0x03
	head[2] = 0x01
	return head
}

// copyPayloadBounded streams payload and enforces strict size limit.
func copyPayloadBounded(dst io.Writer, src io.Reader, limit int64, buf []byte) (int64, error) {
	if dst == nil {
		return 0, ErrNilWriter
	}

	if src == nil {
		return 0, ErrNilReader
	}

	if limit < 0 {
		return 0, ErrSizeOverflow
	}

	if len(buf) == 0 {
		buf = make([]byte, 32*1024)
	}

	var written int64
	for written < limit {
		chunkSize := len(buf)
		remaining := limit - written
		if int64(chunkSize) > remaining {
			chunkSize = int(remaining)
		}

		n, readErr := src.Read(buf[:chunkSize])
		if n > 0 {
			nw, writeErr := dst.Write(buf[:n])
			written += int64(nw)
			if writeErr != nil {
				return written, writeErr
			}

			if nw != n {
				return written, io.ErrShortWrite
			}
		}

		if readErr == nil {
			continue
		}

		if readErr == io.EOF {
			break
		}

		return written, readErr
	}

	if written == limit {
		var probe [1]byte
		n, err := src.Read(probe[:])
		if n > 0 {
			return written, ErrSizeOverflow
		}

		if err != nil && err != io.EOF {
			return written, err
		}
	}

	return written, nil
}

// readPayloadBoundedIntoBuffer reads full payload into destination buffer.
func readPayloadBoundedIntoBuffer(
	dst *bytes.Buffer,
	src io.Reader,
	limit int64,
	sizeHint int64,
	inMemoryLimit int64,
	copyBuf []byte,
) ([]byte, error) {
	if dst == nil {
		return nil, ErrNilWriter
	}

	if sizeHint > 0 && sizeHint <= inMemoryLimit {
		dst.Grow(int(sizeHint))
	}

	written, err := copyPayloadBounded(dst, src, limit, copyBuf)
	if err != nil {
		return nil, err
	}

	if int64(dst.Len()) != written {
		return nil, fmt.Errorf("short read into memory (%d/%d)", dst.Len(), written)
	}

	return dst.Bytes(), nil
}

// checkedDataSize validates entry size for uint32-based fields and running offset.
func checkedDataSize(pathValue string, size int64, currentOffset uint32) (uint32, error) {
	if size < 0 || size > int64(^uint32(0)) {
		return 0, fmt.Errorf("%w: entry %s size %d is out of uint32 range", ErrSizeOverflow, pathValue, size)
	}

	maxEntrySize := int64(^uint32(0)) - int64(currentOffset)
	if size > maxEntrySize {
		return 0, fmt.Errorf("%w: entry %s exceeds 4 GiB window", ErrSizeOverflow, pathValue)
	}

	return uint32(size), nil
}

// checkedU32FromLen safely converts int length to uint32.
func checkedU32FromLen(value int, label string) (uint32, error) {
	if value < 0 || int64(value) > int64(^uint32(0)) {
		return 0, fmt.Errorf("%w: %s %d is out of uint32 range", ErrSizeOverflow, label, value)
	}

	return uint32(value), nil
}

// checkedU8FromLen safely converts int length to uint8.
func checkedU8FromLen(value int, label string) (uint8, error) {
	if value < 0 || value > 0xFF {
		return 0, fmt.Errorf("%w: %s %d is out of uint8 range", ErrSizeOverflow, label, value)
	}

	return uint8(value), nil
}

// fileTreeNode stores recursive FILE tree node used for serializer.
type fileTreeNode struct {
	// entry points to file metadata for file nodes.
	entry *EntryInfo
	// children stores directory children keyed by local name.
	children map[string]*fileTreeNode
	// name is node local name without path separators.
	name string
}

// buildFileChunkBody serializes FILE chunk body from flat entries list.
func buildFileChunkBody(entries []EntryInfo) ([]byte, error) {
	root := &fileTreeNode{
		name:     "",
		children: make(map[string]*fileTreeNode),
	}

	for i := range entries {
		if insertErr := insertFileNode(root, entries[i]); insertErr != nil {
			return nil, insertErr
		}
	}

	var body bytes.Buffer
	if err := writeFileNode(&body, root); err != nil {
		return nil, err
	}

	return body.Bytes(), nil
}

// insertFileNode inserts one flat file entry into tree.
func insertFileNode(root *fileTreeNode, entry EntryInfo) error {
	parts := strings.Split(entry.Path, "/")
	if len(parts) == 0 {
		return fmt.Errorf("%w: empty path", ErrInvalidEntryPath)
	}

	current := root
	for i, part := range parts {
		if part == "" {
			return fmt.Errorf("%w: %q", ErrInvalidEntryPath, entry.Path)
		}

		if current.children == nil {
			current.children = make(map[string]*fileTreeNode)
		}

		child, ok := current.children[part]
		if !ok {
			child = &fileTreeNode{
				name: part,
			}
			current.children[part] = child
		}

		if i == len(parts)-1 {
			if child.entry != nil || len(child.children) != 0 {
				return fmt.Errorf("%w: %q", ErrDuplicateEntryPath, entry.Path)
			}

			copied := entry
			child.entry = &copied
			continue
		}

		if child.entry != nil {
			return fmt.Errorf("%w: %q conflicts with file node", ErrDuplicateEntryPath, entry.Path)
		}

		current = child
	}

	return nil
}

// writeFileNode writes one recursive FILE tree node.
func writeFileNode(dst io.Writer, node *fileTreeNode) error {
	if node == nil {
		return ErrInvalidChunk
	}

	isDirectory := node.entry == nil
	if isDirectory {
		if err := writeDirectoryNode(dst, node); err != nil {
			return err
		}

		return nil
	}

	return writeFileLeaf(dst, node)
}

// writeDirectoryNode writes directory node header and recursively serializes children.
func writeDirectoryNode(dst io.Writer, node *fileTreeNode) error {
	if _, err := dst.Write([]byte{0}); err != nil {
		return fmt.Errorf("write directory entry_type: %w", err)
	}

	if err := writeEntryName(dst, node.name); err != nil {
		return err
	}

	names := sortedNodeNames(node.children)
	childCount, err := checkedU32FromLen(len(names), "directory child_count")
	if err != nil {
		return err
	}

	if err := binary.Write(dst, binary.LittleEndian, childCount); err != nil {
		return fmt.Errorf("write directory child_count: %w", err)
	}

	for _, name := range names {
		if err := writeFileNode(dst, node.children[name]); err != nil {
			return err
		}
	}

	return nil
}

// writeFileLeaf writes FILE node metadata record.
func writeFileLeaf(dst io.Writer, node *fileTreeNode) error {
	if _, err := dst.Write([]byte{1}); err != nil {
		return fmt.Errorf("write file entry_type: %w", err)
	}

	if err := writeEntryName(dst, node.name); err != nil {
		return err
	}

	entry := node.entry
	if entry == nil {
		return ErrInvalidChunk
	}

	if err := binary.Write(dst, binary.LittleEndian, entry.Offset); err != nil {
		return fmt.Errorf("write file offset: %w", err)
	}

	if err := binary.Write(dst, binary.LittleEndian, entry.CompressedSize); err != nil {
		return fmt.Errorf("write file compressed_size: %w", err)
	}

	if err := binary.Write(dst, binary.LittleEndian, entry.OriginalSize); err != nil {
		return fmt.Errorf("write file original_size: %w", err)
	}

	if _, err := dst.Write(entry.Unknown1[:]); err != nil {
		return fmt.Errorf("write file unknown1: %w", err)
	}

	if err := binary.Write(dst, binary.BigEndian, uint32(entry.CompressionType)); err != nil {
		return fmt.Errorf("write file compression_type: %w", err)
	}

	modTimeValue := modTimeToUnixSeconds(entry.ModTime)
	if err := binary.Write(dst, binary.LittleEndian, modTimeValue); err != nil {
		return fmt.Errorf("write file mod_time: %w", err)
	}

	return nil
}

// writeEntryName writes UTF-8 entry name length and bytes.
func writeEntryName(dst io.Writer, name string) error {
	nameBytes := []byte(name)
	if len(nameBytes) > 255 {
		return fmt.Errorf("%w: name %q too long (%d)", ErrInvalidEntryPath, name, len(nameBytes))
	}

	nameLength, err := checkedU8FromLen(len(nameBytes), "name length")
	if err != nil {
		return err
	}

	if _, err := dst.Write([]byte{nameLength}); err != nil {
		return fmt.Errorf("write name length: %w", err)
	}

	if _, err := dst.Write(nameBytes); err != nil {
		return fmt.Errorf("write name bytes: %w", err)
	}

	return nil
}

// sortedNodeNames returns lexicographically sorted child node names.
func sortedNodeNames(children map[string]*fileTreeNode) []string {
	if len(children) == 0 {
		return nil
	}

	names := make([]string, 0, len(children))
	for name := range children {
		names = append(names, name)
	}

	sort.Strings(names)
	return names
}

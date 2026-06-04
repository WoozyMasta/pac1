// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
)

const (
	rdbFormMagic = "FORM"
	rdbFormType  = "RDBC"
	rdbHeadSize  = 32
)

// Format status snapshot:
//   - confirmed node stream layout for types 2/4/5/6/7/22;
//   - confirmed short-tail types: 2/4/5;
//   - confirmed long-tail types: 6/7/22;
//   - needs clarification: exact Key64 algorithm;
//   - needs clarification: exact semantic meaning of FieldA for type=2 and some binary type=6 entries;
//   - needs clarification: exact semantic meaning of FieldB (likely internal class/type id).
//
// If new real-world samples expose a new node type, keep parser strict by default,
// capture at least one binary sample, and only then extend rdbNodeTailLen.

const (
	// RDBNodeTypeReference stores reference-like nodes found in addon databases.
	//
	// In observed addon corpus these nodes are rare and often point to resources
	// that are not packed in local addon PAK files.
	//
	// TODO: verify whether this type models external/base-game references.
	RDBNodeTypeReference RDBNodeType = 2
	// RDBNodeTypeScript stores script source-like resources (.c/.smd in observed data).
	RDBNodeTypeScript RDBNodeType = 4
	// RDBNodeTypeDir stores directory/path-prefix nodes.
	RDBNodeTypeDir RDBNodeType = 5
	// RDBNodeTypeFile stores regular resource file nodes.
	RDBNodeTypeFile RDBNodeType = 6
	// RDBNodeTypeVirtual stores extensionless virtual/group nodes.
	RDBNodeTypeVirtual RDBNodeType = 7
	// RDBNodeTypeLocalization stores localization-specific nodes.
	RDBNodeTypeLocalization RDBNodeType = 22
)

// RDBNodeType is serialized node kind byte after name field.
type RDBNodeType byte

// RDBHeader stores fixed metadata from FORM/RDBC header.
type RDBHeader struct {
	// Version is serialized format version (observed value: 6).
	Version uint32 `json:"version" yaml:"version"`
	// DeclaredFileSize is file size stored in header (little-endian field at offset 16).
	DeclaredFileSize uint32 `json:"declared_file_size" yaml:"declared_file_size"`
	// Reserved0 is opaque u32 field at offset 20.
	// TODO: collect value distribution across larger addon corpus.
	Reserved0 uint32 `json:"reserved0" yaml:"reserved0"`
	// Reserved1 is opaque u32 field at offset 24.
	// TODO: collect value distribution across larger addon corpus.
	Reserved1 uint32 `json:"reserved1" yaml:"reserved1"`
	// Reserved2 is opaque u32 field at offset 28.
	// TODO: collect value distribution across larger addon corpus.
	Reserved2 uint32 `json:"reserved2" yaml:"reserved2"`
}

// RDBStringField stores one editable RDBC node path string.
type RDBStringField struct {
	// Value is decoded string value without trailing NUL byte.
	Value string `json:"value" yaml:"value"`
	// BodyOffset is absolute offset inside body where u32 length prefix starts.
	BodyOffset int `json:"body_offset" yaml:"body_offset"`
}

// RDBPreamble stores optional body prefix before first node stream.
type RDBPreamble struct {
	// Name is optional ASCII identifier before node stream.
	// Observed values: "spruce", "license".
	Name string `json:"name,omitempty" yaml:"name,omitempty"`
	// Count is optional little-endian u32 after Name NUL terminator.
	// In observed base-game files with preamble this equals parsed node count.
	// Keep as independent field because addons may use different behavior.
	// TODO: verify preamble behavior on custom-tool generated RDB files.
	Count uint32 `json:"count,omitempty" yaml:"count,omitempty"`
	// Present reports whether preamble bytes were present in file body.
	Present bool `json:"present" yaml:"present"`
}

// RDBNode stores one decoded node record from RDBC body stream.
type RDBNode struct {
	// Path is node name/path without trailing NUL. Root may be empty string.
	Path string `json:"path" yaml:"path"`
	// BodyOffset is absolute offset in body where u32 name length starts.
	BodyOffset int `json:"body_offset" yaml:"body_offset"`
	// Key64 is opaque 64-bit identifier.
	//
	// Tested and rejected as exact match candidate (raw + normalized path):
	// sdbm/hash_p3d, FNV32/64, CRC32/64 (ISO+ECMA), djb2, Jenkins OAAT,
	// Murmur64A(seed=0), XXH64(seed=0). Also tested and rejected against entry
	// content hashes for common 64-bit algorithms.
	//
	// Additional observed behavior:
	// * mostly unique per node, but rare collisions exist between different paths;
	// * those collisions are often alias-like path variants and can be either
	//   byte-identical content or different content revisions.
	//
	// Current best theory: internal Enfusion resource key/id algorithm.
	// TODO: test collision behavior against controlled rename/content edits.
	Key64 uint64 `json:"key64" yaml:"key64"`
	// ModTimeA is first timestamp-like u32 field (unix seconds in observed files).
	ModTimeA uint32 `json:"mod_time_a" yaml:"mod_time_a"`
	// FieldA is type-dependent payload field.
	//
	// Confirmed behavior:
	// * type=2: opaque value; in observed addon corpus it does not match entry size.
	// * type=4: matches original (logical) file size in bytes.
	// * type=5: observed value is 0.
	// * type=6: extension-dependent behavior:
	//   - for many text-like resources (.et/.emat/.conf/.layout/.bt/.ct/...),
	//     this field matches original size consistently in sampled game data;
	//   - for binary-heavy formats (.xob/.edds/.anm/.ent), this field often
	//     differs from both compressed and original file size.
	//
	// For types 7/22 this field is still treated as opaque.
	// TODO: derive FieldA mapping for type=2 and binary-heavy type=6 clusters.
	FieldA uint32 `json:"field_a" yaml:"field_a"`
	// ModTimeB is second timestamp-like u32 field for long-tail types
	// (6, 7, 22). For short-tail types (2, 4, 5) serialized value is absent.
	//
	// Observed behavior for long-tail types:
	// * usually equals ModTimeA (~79% in sampled game data),
	// * when different, often within small delta, but can diverge by larger range.
	ModTimeB uint32 `json:"mod_time_b,omitempty" yaml:"mod_time_b,omitempty"`
	// FieldB is second type-dependent u32 field for long-tail types
	// (6, 7, 22). For short-tail types (2, 4, 5) serialized value is absent.
	//
	// Tested and rejected:
	// * direct size/offset meaning,
	// * simple extension hash,
	// * simple path hash families listed for Key64.
	//
	// Strong correlation exists with resource families and extension clusters;
	// best current theory is internal resource class/type identifier.
	// TODO: build provisional FieldB map from controlled sample set.
	FieldB uint32 `json:"field_b,omitempty" yaml:"field_b,omitempty"`
	// Flags stores five bytes after Type.
	//
	// Observed values are mostly zeros. For some type=6 records, second byte is
	// set (00 01 00 00 00). That variant appears in a small cluster of prefab
	// vegetation records.
	Flags [5]byte `json:"flags" yaml:"flags"`
	// Type is node kind byte after path field.
	Type RDBNodeType `json:"type" yaml:"type"`
}

// IsLongTail reports whether node stores extra ModTimeB/FieldB fields.
func (n RDBNode) IsLongTail() bool {
	switch n.Type {
	case RDBNodeTypeFile, RDBNodeTypeVirtual, RDBNodeTypeLocalization:
		return true
	default:
		return false
	}
}

// RDB is a structured FORM/RDBC container.
type RDB struct {
	// Preamble stores optional non-node bytes at body start.
	Preamble RDBPreamble `json:"preamble" yaml:"preamble"`
	// Nodes stores parsed node stream.
	Nodes []RDBNode `json:"nodes" yaml:"nodes"`
	// RawBody keeps original body bytes (after fixed header), updated on parse.
	RawBody []byte `json:"-" yaml:"-"`

	// headRaw keeps original fixed header bytes.
	headRaw []byte
	// Header is parsed fixed header metadata.
	Header RDBHeader `json:"header" yaml:"header"`
}

// ReadRDB opens and parses FORM/RDBC file from path.
func ReadRDB(path string) (*RDB, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read RDB: %w", err)
	}

	db, err := ParseRDB(data)
	if err != nil {
		return nil, err
	}

	return db, nil
}

// WriteRDB serializes and writes FORM/RDBC file to path.
func WriteRDB(path string, db *RDB) error {
	if db == nil {
		return ErrNilReader
	}

	data, err := db.MarshalBinary()
	if err != nil {
		return err
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write RDB: %w", err)
	}

	return nil
}

// ParseRDB parses FORM/RDBC bytes.
func ParseRDB(data []byte) (*RDB, error) {
	if len(data) < rdbHeadSize {
		return nil, ErrInvalidRDB
	}

	if string(data[0:4]) != rdbFormMagic || string(data[8:12]) != rdbFormType {
		return nil, ErrInvalidRDB
	}

	formLen := binary.BigEndian.Uint32(data[4:8])
	if int64(formLen)+8 > int64(len(data)) {
		return nil, fmt.Errorf("%w: FORM length exceeds file size", ErrInvalidRDB)
	}

	header := RDBHeader{
		Version:          binary.LittleEndian.Uint32(data[12:16]),
		DeclaredFileSize: binary.LittleEndian.Uint32(data[16:20]),
		Reserved0:        binary.LittleEndian.Uint32(data[20:24]),
		Reserved1:        binary.LittleEndian.Uint32(data[24:28]),
		Reserved2:        binary.LittleEndian.Uint32(data[28:32]),
	}

	headRaw := append([]byte(nil), data[:rdbHeadSize]...)
	body := append([]byte(nil), data[rdbHeadSize:]...)

	preamble, start := parseRDBPreamble(body)
	nodes, err := parseRDBNodes(body, start)
	if err != nil {
		return nil, err
	}

	return &RDB{
		Header:   header,
		Preamble: preamble,
		Nodes:    nodes,
		RawBody:  body,
		headRaw:  headRaw,
	}, nil
}

// Strings returns copy of editable node path fields.
func (db *RDB) Strings() []RDBStringField {
	if db == nil {
		return nil
	}

	out := make([]RDBStringField, 0, len(db.Nodes))
	for i := range db.Nodes {
		out = append(out, RDBStringField{
			BodyOffset: db.Nodes[i].BodyOffset,
			Value:      db.Nodes[i].Path,
		})
	}

	return out
}

// SetString updates node path value by index.
func (db *RDB) SetString(index int, value string) error {
	if db == nil {
		return ErrNilReader
	}

	if index < 0 || index >= len(db.Nodes) {
		return fmt.Errorf("%w: string index %d", ErrEntryNotFound, index)
	}

	if !isLikelyRDBString([]byte(value)) {
		if value != "" {
			return fmt.Errorf("%w: invalid RDB string %q", ErrInvalidEntryPath, value)
		}
	}

	db.Nodes[index].Path = value
	return nil
}

// MarshalBinary serializes RDB back to FORM/RDBC bytes.
func (db *RDB) MarshalBinary() ([]byte, error) {
	if db == nil {
		return nil, ErrNilReader
	}

	body, err := db.marshalBody()
	if err != nil {
		return nil, err
	}

	totalSize := rdbHeadSize + len(body)
	if totalSize > int(^uint32(0)) {
		return nil, ErrSizeOverflow
	}

	head := append([]byte(nil), db.headRaw...)
	if len(head) != rdbHeadSize {
		head = make([]byte, rdbHeadSize)
		copy(head[0:4], []byte(rdbFormMagic))
		copy(head[8:12], []byte(rdbFormType))
	}

	copy(head[0:4], []byte(rdbFormMagic))
	copy(head[8:12], []byte(rdbFormType))
	binary.BigEndian.PutUint32(head[4:8], uint32(totalSize-8))
	binary.LittleEndian.PutUint32(head[12:16], db.Header.Version)
	binary.LittleEndian.PutUint32(head[16:20], uint32(totalSize))
	binary.LittleEndian.PutUint32(head[20:24], db.Header.Reserved0)
	binary.LittleEndian.PutUint32(head[24:28], db.Header.Reserved1)
	binary.LittleEndian.PutUint32(head[28:32], db.Header.Reserved2)

	out := make([]byte, 0, totalSize)
	out = append(out, head...)
	out = append(out, body...)
	return out, nil
}

// WriteTo serializes and writes RDB bytes to writer.
func (db *RDB) WriteTo(dst io.Writer) (int64, error) {
	if dst == nil {
		return 0, ErrNilWriter
	}

	data, err := db.MarshalBinary()
	if err != nil {
		return 0, err
	}

	n, err := dst.Write(data)
	if err != nil {
		return int64(n), err
	}

	return int64(n), nil
}

// marshalBody rebuilds body from preamble and structured node stream.
func (db *RDB) marshalBody() ([]byte, error) {
	total := 0
	if db.Preamble.Present {
		total += len(db.Preamble.Name) + 1 + 4
	}

	for i := range db.Nodes {
		nodeSize := 4 + len(db.Nodes[i].Path) + 1 + 1 + 5 + 8 + 4 + 4
		if db.Nodes[i].IsLongTail() {
			nodeSize += 8
		}

		total += nodeSize
	}

	if total > int(^uint32(0)) {
		return nil, ErrSizeOverflow
	}

	out := make([]byte, 0, total)
	if db.Preamble.Present {
		if !isLikelyRDBPreambleName([]byte(db.Preamble.Name)) {
			return nil, fmt.Errorf("%w: invalid RDB preamble name %q", ErrInvalidRDB, db.Preamble.Name)
		}

		out = append(out, db.Preamble.Name...)
		out = append(out, 0)
		var countBuf [4]byte
		binary.LittleEndian.PutUint32(countBuf[:], db.Preamble.Count)
		out = append(out, countBuf[:]...)
	}

	for i := range db.Nodes {
		n := db.Nodes[i]
		if len(n.Path) > 4095 {
			return nil, fmt.Errorf("%w: RDB path too long %q", ErrSizeOverflow, n.Path)
		}

		if !isLikelyRDBString([]byte(n.Path)) && n.Path != "" {
			return nil, fmt.Errorf("%w: invalid RDB path %q", ErrInvalidEntryPath, n.Path)
		}

		tailLen, err := rdbNodeTailLen(n.Type)
		if err != nil {
			return nil, err
		}

		pathLen := len(n.Path) + 1
		if pathLen < 1 || pathLen > int(^uint32(0)) {
			return nil, ErrSizeOverflow
		}

		var lenBuf [4]byte
		binary.LittleEndian.PutUint32(lenBuf[:], uint32(pathLen))
		out = append(out, lenBuf[:]...)
		out = append(out, n.Path...)
		out = append(out, 0)

		out = append(out, byte(n.Type))
		out = append(out, n.Flags[:]...)

		var u64buf [8]byte
		binary.LittleEndian.PutUint64(u64buf[:], n.Key64)
		out = append(out, u64buf[:]...)

		var u32buf [4]byte
		binary.LittleEndian.PutUint32(u32buf[:], n.ModTimeA)
		out = append(out, u32buf[:]...)
		binary.LittleEndian.PutUint32(u32buf[:], n.FieldA)
		out = append(out, u32buf[:]...)

		if tailLen == 8 {
			binary.LittleEndian.PutUint32(u32buf[:], n.ModTimeB)
			out = append(out, u32buf[:]...)
			binary.LittleEndian.PutUint32(u32buf[:], n.FieldB)
			out = append(out, u32buf[:]...)
		}
	}

	return out, nil
}

// parseRDBPreamble parses optional body prefix before node stream.
func parseRDBPreamble(body []byte) (RDBPreamble, int) {
	if len(body) < 6 {
		return RDBPreamble{}, 0
	}

	nul := -1
	for i := range body {
		if body[i] == 0 {
			nul = i
			break
		}
	}

	if nul <= 0 || nul+5 >= len(body) {
		return RDBPreamble{}, 0
	}

	nameBytes := body[:nul]
	if !isLikelyRDBPreambleName(nameBytes) {
		return RDBPreamble{}, 0
	}

	if body[nul+5] != 1 {
		return RDBPreamble{}, 0
	}

	count := binary.LittleEndian.Uint32(body[nul+1 : nul+5])
	return RDBPreamble{
		Name:    string(nameBytes),
		Count:   count,
		Present: true,
	}, nul + 5
}

// parseRDBNodes parses node stream from body offset.
func parseRDBNodes(body []byte, start int) ([]RDBNode, error) {
	if start < 0 || start > len(body) {
		return nil, fmt.Errorf("%w: bad RDB node start %d", ErrInvalidRDB, start)
	}

	nodes := make([]RDBNode, 0, 1024)
	pos := start
	for pos < len(body) {
		if pos+4 > len(body) {
			return nil, fmt.Errorf("%w: truncated node length at %d", ErrInvalidRDB, pos)
		}

		nameLen := int(binary.LittleEndian.Uint32(body[pos : pos+4]))
		if nameLen < 1 || nameLen > 4096 {
			return nil, fmt.Errorf("%w: invalid node name length %d at %d", ErrInvalidRDB, nameLen, pos)
		}

		nameStart := pos + 4
		nameEnd := nameStart + nameLen
		if nameEnd > len(body) {
			return nil, fmt.Errorf("%w: node name exceeds body at %d", ErrInvalidRDB, pos)
		}

		nameWithNul := body[nameStart:nameEnd]
		if nameWithNul[nameLen-1] != 0 {
			return nil, fmt.Errorf("%w: node name missing NUL at %d", ErrInvalidRDB, pos)
		}

		pathBytes := nameWithNul[:nameLen-1]
		if len(pathBytes) != 0 && !isLikelyRDBString(pathBytes) {
			return nil, fmt.Errorf("%w: invalid node path bytes at %d", ErrInvalidRDB, pos)
		}

		metaPos := nameEnd
		if metaPos+6 > len(body) {
			return nil, fmt.Errorf("%w: truncated node metadata at %d", ErrInvalidRDB, metaPos)
		}

		nodeType := RDBNodeType(body[metaPos])
		tailLen, err := rdbNodeTailLen(nodeType)
		if err != nil {
			return nil, err
		}

		metaCommon := metaPos + 6
		if metaCommon+8+4+4+tailLen > len(body) {
			return nil, fmt.Errorf("%w: node body exceeds RDB at %d", ErrInvalidRDB, metaPos)
		}

		n := RDBNode{
			BodyOffset: pos,
			Path:       string(pathBytes),
			Type:       nodeType,
			Key64:      binary.LittleEndian.Uint64(body[metaCommon : metaCommon+8]),
			ModTimeA:   binary.LittleEndian.Uint32(body[metaCommon+8 : metaCommon+12]),
			FieldA:     binary.LittleEndian.Uint32(body[metaCommon+12 : metaCommon+16]),
		}
		copy(n.Flags[:], body[metaPos+1:metaPos+6])

		if tailLen == 8 {
			n.ModTimeB = binary.LittleEndian.Uint32(body[metaCommon+16 : metaCommon+20])
			n.FieldB = binary.LittleEndian.Uint32(body[metaCommon+20 : metaCommon+24])
		}

		nodes = append(nodes, n)
		pos = metaCommon + 16 + tailLen
	}

	return nodes, nil
}

// rdbNodeTailLen returns per-type trailing u32 payload length in bytes.
func rdbNodeTailLen(nodeType RDBNodeType) (int, error) {
	switch nodeType {
	case RDBNodeTypeReference, RDBNodeTypeScript, RDBNodeTypeDir:
		return 0, nil
	case RDBNodeTypeFile, RDBNodeTypeVirtual, RDBNodeTypeLocalization:
		return 8, nil
	default:
		return 0, fmt.Errorf("%w: unsupported RDB node type %d", ErrInvalidRDB, nodeType)
	}
}

// isLikelyRDBString validates path-like ASCII strings used by resource database.
func isLikelyRDBString(value []byte) bool {
	if len(value) < 1 || len(value) > 4095 {
		return false
	}

	for i := range value {
		b := value[i]
		if b < 32 || b > 126 {
			return false
		}
	}

	return true
}

// isLikelyRDBPreambleName validates optional preamble name bytes.
func isLikelyRDBPreambleName(value []byte) bool {
	if len(value) == 0 || len(value) > 64 {
		return false
	}

	for i := range value {
		b := value[i]
		if b < 32 || b > 126 {
			return false
		}
	}

	return true
}

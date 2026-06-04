// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

// TestParseRDB validates header/preamble/node parse for known node types.
func TestParseRDB(t *testing.T) {
	t.Parallel()

	data := buildTestRDBBytes(t)
	db, err := ParseRDB(data)
	if err != nil {
		t.Fatalf("ParseRDB: %v", err)
	}

	if db.Header.Version != 6 {
		t.Fatalf("Header.Version = %d, want 6", db.Header.Version)
	}

	if !db.Preamble.Present {
		t.Fatal("Preamble.Present = false, want true")
	}

	if db.Preamble.Name != "spruce" {
		t.Fatalf("Preamble.Name = %q, want spruce", db.Preamble.Name)
	}

	if db.Preamble.Count != 6 {
		t.Fatalf("Preamble.Count = %d, want 6", db.Preamble.Count)
	}

	if len(db.Nodes) != 6 {
		t.Fatalf("Nodes len = %d, want 6", len(db.Nodes))
	}

	if db.Nodes[0].Type != RDBNodeTypeDir || db.Nodes[0].Path != "" {
		t.Fatalf("Nodes[0] = %+v, want type=5 empty path", db.Nodes[0])
	}

	if db.Nodes[1].Type != RDBNodeTypeDir || db.Nodes[1].Path != "Navmesh" {
		t.Fatalf("Nodes[1] = %+v, want type=5 path=Navmesh", db.Nodes[1])
	}

	if db.Nodes[2].Type != RDBNodeTypeFile || db.Nodes[2].Path != "Navmesh/Soldiers.nmn" {
		t.Fatalf("Nodes[2] = %+v, want type=6 path=Navmesh/Soldiers.nmn", db.Nodes[2])
	}

	if db.Nodes[2].FieldA != 4545484 {
		t.Fatalf("Nodes[2].FieldA = %d, want 4545484", db.Nodes[2].FieldA)
	}

	if db.Nodes[2].FieldB != 331 {
		t.Fatalf("Nodes[2].FieldB = %d, want 331", db.Nodes[2].FieldB)
	}

	if db.Nodes[2].Flags != [5]byte{0, 1, 0, 0, 0} {
		t.Fatalf("Nodes[2].Flags = %v, want [0 1 0 0 0]", db.Nodes[2].Flags)
	}

	if db.Nodes[3].Type != RDBNodeTypeReference || db.Nodes[3].Path != "Assets/Items/Food/ACE_Banana2.xob" {
		t.Fatalf("Nodes[3] = %+v, want type=2 reference path", db.Nodes[3])
	}

	if db.Nodes[3].FieldA != 1132 {
		t.Fatalf("Nodes[3].FieldA = %d, want 1132", db.Nodes[3].FieldA)
	}

	if db.Nodes[4].Type != RDBNodeTypeScript || db.Nodes[4].Path != "scripts/Game/AI/AIAutotest.c" {
		t.Fatalf("Nodes[4] = %+v, want type=4 script path", db.Nodes[4])
	}

	if db.Nodes[4].Key64 != 0 {
		t.Fatalf("Nodes[4].Key64 = %d, want 0", db.Nodes[4].Key64)
	}

	if db.Nodes[5].Type != RDBNodeTypeVirtual || db.Nodes[5].Path != "AI/BehaviorTrees/Chimera/Soldier" {
		t.Fatalf("Nodes[5] = %+v, want type=7 virtual path", db.Nodes[5])
	}

	fields := db.Strings()
	if len(fields) != 6 {
		t.Fatalf("Strings len = %d, want 6", len(fields))
	}

	if fields[2].Value != "Navmesh/Soldiers.nmn" {
		t.Fatalf("Strings[2] = %q, want Navmesh/Soldiers.nmn", fields[2].Value)
	}
}

// TestRDBRoundTrip validates lossless parse/marshal without edits.
func TestRDBRoundTrip(t *testing.T) {
	t.Parallel()

	data := buildTestRDBBytes(t)
	db, err := ParseRDB(data)
	if err != nil {
		t.Fatalf("ParseRDB: %v", err)
	}

	out, err := db.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}

	if !bytes.Equal(out, data) {
		t.Fatal("MarshalBinary output differs from original")
	}
}

// TestRDBSetString validates editable node path fields.
func TestRDBSetString(t *testing.T) {
	t.Parallel()

	data := buildTestRDBBytes(t)
	db, err := ParseRDB(data)
	if err != nil {
		t.Fatalf("ParseRDB: %v", err)
	}

	if err := db.SetString(2, "Navmesh/NewName.nmn"); err != nil {
		t.Fatalf("SetString: %v", err)
	}

	out, err := db.MarshalBinary()
	if err != nil {
		t.Fatalf("MarshalBinary: %v", err)
	}

	parsed, err := ParseRDB(out)
	if err != nil {
		t.Fatalf("ParseRDB edited: %v", err)
	}

	if parsed.Nodes[2].Path != "Navmesh/NewName.nmn" {
		t.Fatalf("edited value = %q, want Navmesh/NewName.nmn", parsed.Nodes[2].Path)
	}

	if parsed.Nodes[2].Type != RDBNodeTypeFile {
		t.Fatalf("edited node type changed to %d, want %d", parsed.Nodes[2].Type, RDBNodeTypeFile)
	}
}

// TestParseRDBRejectsUnknownType validates parse failure for unsupported type.
func TestParseRDBRejectsUnknownType(t *testing.T) {
	t.Parallel()

	data := buildTestRDBBytes(t)
	for i := 0; i+6 < len(data); i++ {
		if data[i] == 0x06 && data[i+1] == 0x00 && data[i+2] == 0x01 {
			data[i] = 0x63
			break
		}
	}

	_, err := ParseRDB(data)
	if err == nil {
		t.Fatal("ParseRDB error = nil, want error for unknown node type")
	}
}

// buildTestRDBBytes builds deterministic FORM/RDBC sample with preamble and mixed node types.
func buildTestRDBBytes(t *testing.T) []byte {
	t.Helper()

	body := make([]byte, 0, 512)
	body = append(body, []byte("spruce")...)
	body = append(body, 0)
	body = appendU32LE(body, 6)

	body = appendRDBNode(body, RDBNode{
		Path:     "",
		Type:     RDBNodeTypeDir,
		Flags:    [5]byte{0, 0, 0, 0, 0},
		Key64:    0,
		ModTimeA: 1716075819,
		FieldA:   0,
	})

	body = appendRDBNode(body, RDBNode{
		Path:     "Navmesh",
		Type:     RDBNodeTypeDir,
		Flags:    [5]byte{0, 0, 0, 0, 0},
		Key64:    0xDA65939871EA027C,
		ModTimeA: 1716072903,
		FieldA:   0,
	})

	body = appendRDBNode(body, RDBNode{
		Path:     "Navmesh/Soldiers.nmn",
		Type:     RDBNodeTypeFile,
		Flags:    [5]byte{0, 1, 0, 0, 0},
		Key64:    0x72964EA7660DB8E7,
		ModTimeA: 1716072932,
		FieldA:   4545484,
		ModTimeB: 1710059002,
		FieldB:   331,
	})

	body = appendRDBNode(body, RDBNode{
		Path:     "Assets/Items/Food/ACE_Banana2.xob",
		Type:     RDBNodeTypeReference,
		Flags:    [5]byte{0, 0, 0, 0, 0},
		Key64:    0x5FF45AA07210106E,
		ModTimeA: 1739478846,
		FieldA:   1132,
	})

	body = appendRDBNode(body, RDBNode{
		Path:     "scripts/Game/AI/AIAutotest.c",
		Type:     RDBNodeTypeScript,
		Flags:    [5]byte{0, 0, 0, 0, 0},
		Key64:    0,
		ModTimeA: 1716196457,
		FieldA:   6410,
	})

	body = appendRDBNode(body, RDBNode{
		Path:     "AI/BehaviorTrees/Chimera/Soldier",
		Type:     RDBNodeTypeVirtual,
		Flags:    [5]byte{0, 0, 0, 0, 0},
		Key64:    0x51EA4A5E3D6869BA,
		ModTimeA: 1716188898,
		FieldA:   0,
		ModTimeB: 1716188898,
		FieldB:   294,
	})

	totalSize := rdbHeadSize + len(body)
	head := make([]byte, rdbHeadSize)
	copy(head[0:4], []byte(rdbFormMagic))
	binary.BigEndian.PutUint32(head[4:8], uint32(totalSize-8))
	copy(head[8:12], []byte(rdbFormType))
	binary.LittleEndian.PutUint32(head[12:16], 6)
	binary.LittleEndian.PutUint32(head[16:20], uint32(totalSize))
	binary.LittleEndian.PutUint32(head[20:24], 0)
	binary.LittleEndian.PutUint32(head[24:28], 0)
	binary.LittleEndian.PutUint32(head[28:32], 2)

	out := make([]byte, 0, totalSize)
	out = append(out, head...)
	out = append(out, body...)
	return out
}

// appendRDBNode appends one encoded node in parsed stream format.
func appendRDBNode(dst []byte, node RDBNode) []byte {
	dst = appendU32LE(dst, uint32(len(node.Path)+1))
	dst = append(dst, node.Path...)
	dst = append(dst, 0)
	dst = append(dst, byte(node.Type))
	dst = append(dst, node.Flags[:]...)
	dst = appendU64LE(dst, node.Key64)
	dst = appendU32LE(dst, node.ModTimeA)
	dst = appendU32LE(dst, node.FieldA)

	if node.IsLongTail() {
		dst = appendU32LE(dst, node.ModTimeB)
		dst = appendU32LE(dst, node.FieldB)
	}

	return dst
}

// appendU32LE appends little-endian u32 value.
func appendU32LE(dst []byte, value uint32) []byte {
	var buf [4]byte
	binary.LittleEndian.PutUint32(buf[:], value)
	return append(dst, buf[:]...)
}

// appendU64LE appends little-endian u64 value.
func appendU64LE(dst []byte, value uint64) []byte {
	var buf [8]byte
	binary.LittleEndian.PutUint64(buf[:], value)
	return append(dst, buf[:]...)
}

// TestReadWriteRDB validates file-based RDB API with local test data only.
func TestReadWriteRDB(t *testing.T) {
	t.Parallel()

	data := buildTestRDBBytes(t)
	dir := t.TempDir()

	inPath := filepath.Join(dir, "input.rdb")
	outPath := filepath.Join(dir, "output.rdb")

	if err := os.WriteFile(inPath, data, 0o600); err != nil {
		t.Fatalf("write input file: %v", err)
	}

	db, err := ReadRDB(inPath)
	if err != nil {
		t.Fatalf("ReadRDB(%q): %v", inPath, err)
	}

	if len(db.Nodes) != 6 {
		t.Fatalf("ReadRDB(%q): nodes=%d, want 6", inPath, len(db.Nodes))
	}

	if err := WriteRDB(outPath, db); err != nil {
		t.Fatalf("WriteRDB(%q): %v", outPath, err)
	}

	out, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}

	if !bytes.Equal(out, data) {
		t.Fatalf("ReadRDB/WriteRDB roundtrip mismatch")
	}
}

// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

/*
Package pak1 provides read, extract, pack, and transactional edit operations
for Arma Reforger PAC1 (".pak") archives.

The package parses FORM/PAC1 container layout and exposes file metadata from
the FILE tree, including payload offsets, sizes, compression markers, and
entry modification time.

Typical workflow:

  - open archive with [Open]
  - inspect entries via [Reader.EntryCount], [Reader.EntryAt], or
    [Reader.ForEachEntry]
  - read data with [Reader.OpenEntry], [Reader.ReadEntry], or
    [Reader.ReadRawEntry]
  - extract files with [Reader.Extract]
  - pack new archive with [Pack] or [PackFile]
  - update existing archive atomically via [OpenEditor] and [Editor.Commit]

Example (open and read):

	r, err := pak1.Open("data.pak")
	if err != nil {
		return err
	}
	defer r.Close()

	first, ok := r.EntryAt(0)
	if !ok {
		return nil
	}

	payload, err := r.ReadEntry(first.Path)
	if err != nil {
		return err
	}
	_ = payload

Example (extract):

	err = r.Extract(ctx, "out", pak1.ExtractOptions{
		MaxWorkers: 4,
	})
	if err != nil {
		return err
	}

Example (pack):

	res, err := pak1.PackFile(ctx, "out.pak", inputs, pak1.PackOptions{})
	if err != nil {
		return err
	}
	_ = res

Example (transactional edit):

	editor, err := pak1.OpenEditor("addon.pak", pak1.EditOptions{BackupKeep: 1})
	if err != nil {
		return err
	}

	if err := editor.DeleteDir("obsolete"); err != nil {
		return err
	}

	_, err = editor.Commit(ctx)
	if err != nil {
		return err
	}
*/
package pak1

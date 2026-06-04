// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pac1

package pac1

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Editor accumulates archive edit operations and applies them on Commit.
type Editor struct {
	// path is archive path edited by this instance.
	path string
	// ops is staged operation queue in call order.
	ops []editOperation
	// opts stores commit behavior options.
	opts EditOptions
}

// editOperation stores one staged editor operation.
type editOperation struct {
	// inputs is used by add/replace operations.
	inputs []Input
	// paths is used by delete/delete-dir operations.
	paths []string
	// kind is operation type.
	kind editOperationKind
}

// editOperationKind is staged operation discriminator.
type editOperationKind uint8

const (
	// editOperationAdd appends new file entries.
	editOperationAdd editOperationKind = iota + 1
	// editOperationReplace replaces existing file entries.
	editOperationReplace
	// editOperationDelete removes selected file entries by exact path.
	editOperationDelete
	// editOperationDeleteDir removes file entries by path prefix.
	editOperationDeleteDir
)

// OpenEditor creates staged editor for file-based archive rewrite workflow.
func OpenEditor(path string, opts EditOptions) (*Editor, error) {
	if strings.TrimSpace(path) == "" {
		return nil, ErrInvalidEntryPath
	}

	opts.applyDefaults()
	return &Editor{
		opts: opts,
		path: path,
		ops:  make([]editOperation, 0, 8),
	}, nil
}

// Add stages creation of new entries. Fails on duplicates during Commit.
func (e *Editor) Add(inputs ...Input) error {
	if e == nil {
		return ErrNilReader
	}

	normalized, err := normalizeEditorInputs(inputs)
	if err != nil {
		return err
	}

	e.ops = append(e.ops, editOperation{
		kind:   editOperationAdd,
		inputs: normalized,
	})
	return nil
}

// Replace stages replacement of existing entries by path.
func (e *Editor) Replace(inputs ...Input) error {
	if e == nil {
		return ErrNilReader
	}

	normalized, err := normalizeEditorInputs(inputs)
	if err != nil {
		return err
	}

	e.ops = append(e.ops, editOperation{
		kind:   editOperationReplace,
		inputs: normalized,
	})
	return nil
}

// Delete stages exact-path removal operations.
func (e *Editor) Delete(paths ...string) error {
	if e == nil {
		return ErrNilReader
	}

	normalized, err := normalizeEditorPaths(paths)
	if err != nil {
		return err
	}

	e.ops = append(e.ops, editOperation{
		kind:  editOperationDelete,
		paths: normalized,
	})
	return nil
}

// DeleteDir stages directory-prefix removal operations.
func (e *Editor) DeleteDir(prefixes ...string) error {
	if e == nil {
		return ErrNilReader
	}

	normalized, err := normalizeEditorPaths(prefixes)
	if err != nil {
		return err
	}

	e.ops = append(e.ops, editOperation{
		kind:  editOperationDeleteDir,
		paths: normalized,
	})
	return nil
}

// Commit applies staged operations transactionally and returns pack result.
func (e *Editor) Commit(ctx context.Context) (*PackResult, error) {
	if e == nil {
		return nil, ErrNilReader
	}

	if ctx == nil {
		ctx = context.Background()
	}

	backupPath, err := prepareBackupPath(e.path, e.opts.BackupKeep)
	if err != nil {
		return nil, err
	}

	if err := os.Rename(e.path, backupPath); err != nil {
		return nil, fmt.Errorf("create backup: %w", err)
	}

	result, commitErr := e.commitFromBackup(ctx, backupPath)
	if commitErr != nil {
		if restoreErr := restoreBackup(e.path, backupPath); restoreErr != nil {
			return nil, fmt.Errorf("%w; rollback failed: %v", commitErr, restoreErr)
		}

		return nil, commitErr
	}

	if cleanupErr := cleanupBackupPath(backupPath, e.opts.BackupKeep); cleanupErr != nil {
		return nil, cleanupErr
	}

	// Commit successful, clear staged operations.
	e.ops = e.ops[:0]
	return result, nil
}

// commitFromBackup rewrites archive from prepared backup source file.
func (e *Editor) commitFromBackup(ctx context.Context, backupPath string) (*PackResult, error) {
	srcReader, err := Open(backupPath)
	if err != nil {
		return nil, fmt.Errorf("open backup archive: %w", err)
	}

	defer func() {
		_ = srcReader.Close()
	}()

	rewritePlan, err := buildEditRewritePlan(srcReader, e.ops)
	if err != nil {
		return nil, err
	}

	packOpts := e.opts.PackOptions
	if len(packOpts.Head) == 0 {
		packOpts.Head = srcReader.Head()
	}

	outFile, err := os.OpenFile(e.path, os.O_RDWR|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("create edited PAK: %w", err)
	}

	result, err := rewriteArchive(ctx, outFile, srcReader.ra, rewritePlan, packOpts)
	if err != nil {
		_ = outFile.Close()
		return nil, err
	}

	if syncErr := outFile.Sync(); syncErr != nil {
		_ = outFile.Close()
		return nil, fmt.Errorf("sync edited PAK: %w", syncErr)
	}

	closeErr := outFile.Close()
	if closeErr != nil {
		return nil, fmt.Errorf("close edited PAK: %w", closeErr)
	}

	return result, nil
}

// buildEditRewritePlan applies staged operations and returns final rewrite plan.
func buildEditRewritePlan(srcReader *Reader, ops []editOperation) ([]rewriteEntry, error) {
	if srcReader == nil {
		return nil, ErrNilReader
	}

	state := make(map[string]rewriteEntry, len(srcReader.entries))
	for i := range srcReader.entries {
		sourceEntry := srcReader.entries[i]
		pathKey := strings.ToLower(NormalizePath(sourceEntry.Path))
		sourceCopy := sourceEntry
		state[pathKey] = rewriteEntry{
			path:   sourceEntry.Path,
			source: &sourceCopy,
		}
	}

	for _, op := range ops {
		switch op.kind {
		case editOperationAdd:
			for _, in := range op.inputs {
				key := strings.ToLower(NormalizePath(in.Path))
				if _, exists := state[key]; exists {
					return nil, fmt.Errorf("%w: %q", ErrDuplicateEntryPath, in.Path)
				}

				inputCopy := in
				state[key] = rewriteEntry{
					path:  in.Path,
					input: &inputCopy,
				}
			}
		case editOperationReplace:
			for _, in := range op.inputs {
				key := strings.ToLower(NormalizePath(in.Path))
				if _, exists := state[key]; !exists {
					return nil, fmt.Errorf("%w: %q", ErrEntryNotFound, in.Path)
				}

				inputCopy := in
				state[key] = rewriteEntry{
					path:  in.Path,
					input: &inputCopy,
				}
			}
		case editOperationDelete:
			for _, pathValue := range op.paths {
				key := strings.ToLower(NormalizePath(pathValue))
				delete(state, key)
			}
		case editOperationDeleteDir:
			for _, prefix := range op.paths {
				prefixNorm := NormalizePath(prefix)
				prefixLower := strings.ToLower(prefixNorm)
				prefixLowerSlash := prefixLower + "/"
				for key := range state {
					if key == prefixLower || strings.HasPrefix(key, prefixLowerSlash) {
						delete(state, key)
					}
				}
			}
		default:
			return nil, fmt.Errorf("%w: unknown edit operation %d", ErrInvalidChunk, op.kind)
		}
	}

	plan := make([]rewriteEntry, 0, len(state))
	for _, item := range state {
		plan = append(plan, item)
	}

	sort.Slice(plan, func(i, j int) bool {
		return plan[i].path < plan[j].path
	})

	return plan, nil
}

// normalizeEditorInputs validates and normalizes staged input list.
func normalizeEditorInputs(inputs []Input) ([]Input, error) {
	if len(inputs) == 0 {
		return nil, ErrEmptyInputs
	}

	normalized := make([]Input, len(inputs))
	seen := make(map[string]string, len(inputs))
	for i := range inputs {
		if inputs[i].Open == nil {
			return nil, fmt.Errorf("%w: input %q has nil Open", ErrNilReader, inputs[i].Path)
		}

		pathValue, err := normalizeArchiveEntryPath(inputs[i].Path)
		if err != nil {
			return nil, err
		}

		key := strings.ToLower(pathValue)
		if prev, exists := seen[key]; exists {
			return nil, fmt.Errorf("%w: %q conflicts with %q", ErrDuplicateEntryPath, pathValue, prev)
		}

		seen[key] = pathValue
		normalized[i] = inputs[i]
		normalized[i].Path = pathValue
	}

	return normalized, nil
}

// normalizeEditorPaths validates and normalizes staged path list.
func normalizeEditorPaths(paths []string) ([]string, error) {
	if len(paths) == 0 {
		return nil, fmt.Errorf("%w: empty paths", ErrInvalidEntryPath)
	}

	normalized := make([]string, len(paths))
	for i := range paths {
		pathValue, err := normalizeArchiveEntryPath(paths[i])
		if err != nil {
			return nil, err
		}

		normalized[i] = pathValue
	}

	return normalized, nil
}

// prepareBackupPath rotates old backups and returns target backup path for current commit.
func prepareBackupPath(path string, keep int) (string, error) {
	if keep < 0 {
		keep = 0
	}

	base := path + ".bak"
	if keep <= 1 {
		_ = os.Remove(base)
		return base, nil
	}

	// keep N means keep .bak + .bak.1..N-1
	maxSuffix := keep - 1
	_ = os.Remove(fmt.Sprintf("%s.%d", base, maxSuffix))
	for idx := maxSuffix - 1; idx >= 1; idx-- {
		from := fmt.Sprintf("%s.%d", base, idx)
		to := fmt.Sprintf("%s.%d", base, idx+1)
		if _, err := os.Stat(from); err == nil {
			if renameErr := os.Rename(from, to); renameErr != nil {
				return "", fmt.Errorf("rotate backup %s -> %s: %w", from, to, renameErr)
			}
		}
	}

	if _, err := os.Stat(base); err == nil {
		if renameErr := os.Rename(base, base+".1"); renameErr != nil {
			return "", fmt.Errorf("rotate backup %s -> %s: %w", base, base+".1", renameErr)
		}
	}

	return base, nil
}

// restoreBackup restores backup archive back to original path.
func restoreBackup(dstPath string, backupPath string) error {
	_ = os.Remove(dstPath)
	if err := os.Rename(backupPath, dstPath); err != nil {
		return fmt.Errorf("restore backup: %w", err)
	}

	return nil
}

// cleanupBackupPath removes backup after successful commit when keep=0.
func cleanupBackupPath(backupPath string, keep int) error {
	if keep > 0 {
		return nil
	}

	if err := os.Remove(backupPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("remove backup: %w", err)
	}

	return nil
}

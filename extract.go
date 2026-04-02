// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pak1

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sync"
)

// extractCopyBufferSize defines per-worker buffer size for extraction copy.
const extractCopyBufferSize = 64 * 1024

// extractWorkItem stores one selected entry with prepared output path.
type extractWorkItem struct {
	relPath string
	entry   EntryInfo
}

// Extract writes selected entries to dstDir. Extraction is parallelized by MaxWorkers.
func (r *Reader) Extract(ctx context.Context, dstDir string, opts ExtractOptions) error {
	if r == nil || r.ra == nil {
		return ErrNilReader
	}

	r.mu.Lock()
	closed := r.closed
	r.mu.Unlock()
	if closed {
		return ErrClosed
	}

	if ctx == nil {
		ctx = context.Background()
	}

	entries := r.entries
	if opts.Entries != nil {
		entries = opts.Entries
	}

	if len(entries) == 0 {
		return nil
	}

	dstRootAbs, err := filepath.Abs(dstDir)
	if err != nil {
		return fmt.Errorf("resolve output dir: %w", err)
	}

	if err := os.MkdirAll(dstRootAbs, 0o750); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	workItems, err := prepareExtractWorkItems(entries, opts.RawNames)
	if err != nil {
		return err
	}

	if len(workItems) == 0 {
		return nil
	}

	workers := opts.MaxWorkers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0)
	}
	if workers < 1 {
		workers = 1
	}

	queueSize := workers * 4
	queueSize = max(queueSize, 1)

	tasks := make(chan extractWorkItem, queueSize)
	errCh := make(chan error, len(workItems))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Go(func() {
			copyBuf := make([]byte, extractCopyBufferSize)
			for task := range tasks {
				err := r.extractOne(ctx, dstRootAbs, task, copyBuf, opts)
				select {
				case errCh <- err:
				case <-ctx.Done():
					return
				}
			}
		})
	}

	for _, task := range workItems {
		select {
		case <-ctx.Done():
			close(tasks)
			wg.Wait()
			return ctx.Err()
		case tasks <- task:
		}
	}

	close(tasks)
	wg.Wait()
	close(errCh)

	var first error
	for err := range errCh {
		if err != nil && first == nil {
			first = err
		}
	}

	return first
}

// prepareExtractWorkItems validates selected entries and prepares relative paths.
func prepareExtractWorkItems(entries []EntryInfo, rawNames bool) ([]extractWorkItem, error) {
	workItems := make([]extractWorkItem, 0, len(entries))
	for i := range entries {
		entryPath := entries[i].Path
		var (
			normalizedPath string
			err            error
		)

		if rawNames {
			normalizedPath, err = normalizeExtractEntryPath(entryPath)
		} else {
			normalizedPath, err = sanitizeExtractPath(entryPath)
		}
		if err != nil {
			return nil, fmt.Errorf("normalize extract path %s: %w", entryPath, err)
		}

		workItems = append(workItems, extractWorkItem{
			relPath: filepath.FromSlash(normalizedPath),
			entry:   entries[i],
		})
	}

	return workItems, nil
}

// extractOne writes one entry to output root.
func (r *Reader) extractOne(
	ctx context.Context,
	dstRootAbs string,
	task extractWorkItem,
	copyBuf []byte,
	opts ExtractOptions,
) error {
	select {
	case <-ctx.Done():
		return ctx.Err()
	default:
	}

	outPath := filepath.Join(dstRootAbs, task.relPath)
	if err := ensurePathInsideRoot(dstRootAbs, outPath); err != nil {
		return err
	}

	parentDir := filepath.Dir(outPath)
	if err := os.MkdirAll(parentDir, 0o750); err != nil {
		return fmt.Errorf("create output directory %s: %w", parentDir, err)
	}

	var (
		rc  io.ReadCloser
		err error
	)

	if opts.RawPayload {
		rc, err = r.openEntryByInfo(&task.entry, true, task.entry.Path)
	} else {
		rc, err = r.openEntryByInfo(&task.entry, false, task.entry.Path)
	}
	if err != nil {
		return err
	}
	defer func() { _ = rc.Close() }()

	file, err := os.OpenFile(outPath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("open output file %s: %w", outPath, err)
	}

	written, copyErr := copyExtractData(file, rc, copyBuf)
	closeErr := file.Close()
	if copyErr != nil {
		return fmt.Errorf("write %s: %w", task.entry.Path, copyErr)
	}

	if closeErr != nil {
		return fmt.Errorf("close %s: %w", task.entry.Path, closeErr)
	}

	if opts.OnEntryDone != nil {
		opts.OnEntryDone(task.entry, written, outPath)
	}

	return nil
}

// ensurePathInsideRoot validates that resolved output path does not escape root.
func ensurePathInsideRoot(root string, target string) error {
	rootClean := filepath.Clean(root)
	targetClean := filepath.Clean(target)

	rel, err := filepath.Rel(rootClean, targetClean)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrExtractPathOutsideRoot, err)
	}

	if rel == ".." || len(rel) >= 3 && rel[:3] == "..\\" || len(rel) >= 3 && rel[:3] == "../" {
		return fmt.Errorf("%w: %s", ErrExtractPathOutsideRoot, target)
	}

	return nil
}

// copyExtractData copies entry stream to output file using fixed buffer.
func copyExtractData(dst *os.File, src io.Reader, buf []byte) (int64, error) {
	if len(buf) == 0 {
		return 0, io.ErrShortBuffer
	}

	var total int64
	for {
		readN, readErr := src.Read(buf)
		if readN > 0 {
			writeN, writeErr := dst.Write(buf[:readN])
			total += int64(writeN)
			if writeErr != nil {
				return total, writeErr
			}

			if writeN != readN {
				return total, io.ErrShortWrite
			}
		}

		if readErr == nil {
			continue
		}

		if readErr == io.EOF {
			return total, nil
		}

		return total, readErr
	}
}

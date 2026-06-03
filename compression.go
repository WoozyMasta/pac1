// SPDX-License-Identifier: MIT
// Copyright (c) 2026 WoozyMasta
// Source: github.com/woozymasta/pak1

package pac1

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"sync"

	"github.com/woozymasta/pathrules"
)

var (
	// zlibBufferPool reuses compression output buffers between pack entries.
	zlibBufferPool = sync.Pool{
		New: func() any {
			return &bytes.Buffer{}
		},
	}
	// zlibWriterPool reuses zlib writers between pack entries.
	zlibWriterPool = sync.Pool{
		New: func() any {
			return zlib.NewWriter(io.Discard)
		},
	}
)

// compressMatcher holds compiled allow-list rules for compression.
type compressMatcher struct {
	matcher *pathrules.Matcher
}

// newCompressMatcher compiles compression path rules.
func newCompressMatcher(rules []pathrules.Rule, opts pathrules.MatcherOptions) (*compressMatcher, error) {
	rules = normalizeCompressRules(rules)
	if len(rules) == 0 {
		return nil, nil
	}

	matcher, err := pathrules.NewMatcher(rules, opts)
	if err != nil {
		return nil, fmt.Errorf("%w: compile rules: %w", ErrInvalidCompressPattern, err)
	}

	return &compressMatcher{matcher: matcher}, nil
}

// normalizeCompressRules normalizes rule patterns and drops empty patterns.
func normalizeCompressRules(rules []pathrules.Rule) []pathrules.Rule {
	normalized := make([]pathrules.Rule, 0, len(rules))
	for _, rule := range rules {
		pattern := normalizePathForMatching(rule.Pattern)
		if pattern == "" {
			continue
		}

		normalized = append(normalized, pathrules.Rule{
			Action:  rule.Action,
			Pattern: pattern,
		})
	}

	return normalized
}

// Match reports whether path is included by at least one compress rule.
func (m *compressMatcher) Match(pathValue string) bool {
	if m == nil || m.matcher == nil {
		return false
	}

	candidate := NormalizePath(pathValue)
	if candidate == "" {
		return false
	}

	return m.matcher.Included(candidate, false)
}

// shouldCompress returns true if path and size pass compression policy.
func shouldCompress(opts PackOptions, matcher *compressMatcher, pathValue string, size uint32) bool {
	if !shouldCompressBySize(opts, size) {
		return false
	}

	if matcher == nil {
		return false
	}

	return matcher.Match(pathValue)
}

// shouldCompressBySize reports whether payload size fits compression boundaries.
func shouldCompressBySize(opts PackOptions, size uint32) bool {
	if size > opts.MaxCompressSize || size < opts.MinCompressSize {
		return false
	}

	return true
}

// compressZlib compresses source payload into zlib stream bytes.
func compressZlib(src []byte) ([]byte, error) {
	dst := zlibBufferPool.Get().(*bytes.Buffer) //nolint:forcetypeassert // pool contains only *bytes.Buffer
	dst.Reset()
	defer zlibBufferPool.Put(dst)

	zw := zlibWriterPool.Get().(*zlib.Writer) //nolint:forcetypeassert // pool contains only *zlib.Writer
	zw.Reset(dst)
	if _, err := zw.Write(src); err != nil {
		_ = zw.Close()
		zw.Reset(io.Discard)
		zlibWriterPool.Put(zw)
		return nil, err
	}

	if err := zw.Close(); err != nil {
		zw.Reset(io.Discard)
		zlibWriterPool.Put(zw)
		return nil, err
	}

	zw.Reset(io.Discard)
	zlibWriterPool.Put(zw)

	out := append([]byte(nil), dst.Bytes()...)
	return out, nil
}

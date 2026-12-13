// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import "context"

// Page is the typed counterpart of the server PaginationEnvelope.
type Page[T any] struct {
	Items      []T
	Total      int64
	Page       int
	PageSize   int
	TotalPages int
}

// PageFetcher returns one page of a paged collection. Page numbers are
// 1-based, matching the REST contract.
type PageFetcher[T any] func(ctx context.Context, page, pageSize int) (Page[T], error)

// Iterator walks a paged collection transparently, fetching the next page
// only when the current one is exhausted. It is not safe for concurrent
// use; build one iterator per goroutine.
type Iterator[T any] struct {
	fetch    PageFetcher[T]
	pageSize int

	page      int
	items     []T
	idx       int
	exhausted bool
}

// DefaultPageSize is applied when NewIterator receives a non-positive size.
const DefaultPageSize = 50

// NewIterator builds an iterator with the given page size.
func NewIterator[T any](fetch PageFetcher[T], pageSize int) *Iterator[T] {
	if pageSize <= 0 {
		pageSize = DefaultPageSize
	}
	return &Iterator[T]{fetch: fetch, pageSize: pageSize}
}

// Next returns the next item. The boolean is false at the end of the
// collection.
func (it *Iterator[T]) Next(ctx context.Context) (T, bool, error) {
	var zero T
	if it.idx >= len(it.items) {
		if it.exhausted {
			return zero, false, nil
		}
		if err := it.loadPage(ctx); err != nil {
			return zero, false, err
		}
		if len(it.items) == 0 {
			return zero, false, nil
		}
	}
	v := it.items[it.idx]
	it.idx++
	return v, true, nil
}

// All drains the iterator and returns every item as one slice. The result
// is a non-nil empty slice when the collection is empty, matching the
// server's no-null-arrays contract.
func (it *Iterator[T]) All(ctx context.Context) ([]T, error) {
	out := make([]T, 0)
	for {
		v, ok, err := it.Next(ctx)
		if err != nil {
			return nil, err
		}
		if !ok {
			return out, nil
		}
		out = append(out, v)
	}
}

// loadPage fetches the next page and advances the window.
func (it *Iterator[T]) loadPage(ctx context.Context) error {
	it.page++
	page, err := it.fetch(ctx, it.page, it.pageSize)
	if err != nil {
		it.page--
		return err
	}
	// Normalize defensively: the contract forbids null arrays.
	if page.Items == nil {
		page.Items = make([]T, 0)
	}
	it.items = page.Items
	it.idx = 0
	if it.page >= page.TotalPages || len(page.Items) < it.pageSize {
		it.exhausted = true
	}
	return nil
}

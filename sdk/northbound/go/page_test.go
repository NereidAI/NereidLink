// Copyright (C) 2026 YIQISOFT
// SPDX-License-Identifier: Apache-2.0

package nlk

import (
	"context"
	"errors"
	"testing"
)

func TestIteratorWalksPages(t *testing.T) {
	calls := 0
	fetch := func(_ context.Context, page, pageSize int) (Page[int], error) {
		calls++
		if pageSize != 2 {
			t.Fatalf("pageSize = %d, want 2", pageSize)
		}
		all := []int{1, 2, 3, 4, 5}
		start := (page - 1) * pageSize
		if start >= len(all) {
			return Page[int]{Items: []int{}, Total: int64(len(all)), Page: page,
				PageSize: pageSize, TotalPages: 3}, nil
		}
		end := start + pageSize
		if end > len(all) {
			end = len(all)
		}
		return Page[int]{Items: all[start:end], Total: int64(len(all)), Page: page,
			PageSize: pageSize, TotalPages: 3}, nil
	}

	it := NewIterator(fetch, 2)
	got, err := it.All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 5 || got[0] != 1 || got[4] != 5 {
		t.Fatalf("iterated values = %v", got)
	}
	if calls != 3 {
		t.Fatalf("fetch calls = %d, want 3", calls)
	}
}

func TestIteratorEmptyCollection(t *testing.T) {
	it := NewIterator(func(context.Context, int, int) (Page[string], error) {
		return Page[string]{Items: nil, TotalPages: 0}, nil
	}, 10)
	got, err := it.All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || len(got) != 0 {
		t.Fatalf("empty collection must be a non-nil empty slice, got %#v", got)
	}
}

func TestIteratorPropagatesFetchError(t *testing.T) {
	boom := errors.New("boom")
	it := NewIterator(func(context.Context, int, int) (Page[int], error) {
		return Page[int]{}, boom
	}, 5)
	if _, err := it.All(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("want wrapped boom error, got %v", err)
	}
}

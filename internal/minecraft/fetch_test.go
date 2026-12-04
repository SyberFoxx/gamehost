package minecraft

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// countingFetcher fails or answers and counts the calls.
type countingFetcher struct {
	body string
	err  error
	call int
}

func (f *countingFetcher) Get(_ context.Context, _ string) ([]byte, error) {
	f.call++
	return []byte(f.body), f.err
}

// covers a fresh cached body skipping the network
func TestCachedFreshSkipsNext(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	next := &countingFetcher{body: "fresh"}
	cache := Cached{Next: next, Dir: dir, TTL: time.Hour}

	if _, err := cache.Get(context.Background(), "https://example.invalid/a"); err != nil {
		t.Fatalf("first Get() error = %v", err)
	}
	got, err := cache.Get(context.Background(), "https://example.invalid/a")
	if err != nil {
		t.Fatalf("second Get() error = %v", err)
	}
	if string(got) != "fresh" {
		t.Errorf("body = %q", got)
	}
	if next.call != 1 {
		t.Errorf("calls = %d, want 1", next.call)
	}
}

// covers an expired body surviving a failed fetch
func TestCachedStaleFallback(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	next := &countingFetcher{body: "new"}
	probe := Cached{Next: next, Dir: dir, TTL: time.Hour}
	if _, err := probe.Get(context.Background(), "https://example.invalid/a"); err != nil {
		t.Fatalf("warm the cache: %v", err)
	}

	path := filepath.Join(dir, cacheName("https://example.invalid/a"))
	old := time.Now().Add(-3 * time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}

	offline := Cached{Next: &countingFetcher{err: errors.New("offline")}, Dir: dir, TTL: time.Hour}
	got, err := offline.Get(context.Background(), "https://example.invalid/a")
	if err != nil {
		t.Fatalf("Get() error = %v", err)
	}
	if string(got) != "new" {
		t.Errorf("body = %q, want the stale copy", got)
	}
}

// covers a failed fetch with nothing cached
func TestCachedNoFallback(t *testing.T) {
	t.Parallel()

	boom := errors.New("offline")
	cache := Cached{Next: &countingFetcher{err: boom}, Dir: t.TempDir(), TTL: time.Hour}
	if _, err := cache.Get(context.Background(), "https://example.invalid/a"); !errors.Is(err, boom) {
		t.Fatalf("error = %v, want %v", err, boom)
	}
}

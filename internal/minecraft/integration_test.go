//go:build integration

package minecraft

import (
	"context"
	"testing"
)

// TestLiveCatalog checks the parsers against the publishers, not fixtures.
// Run with: go test -tags integration ./internal/minecraft
func TestLiveCatalog(t *testing.T) {
	ctx := context.Background()
	catalog := NewCatalog(HTTPFetcher{})

	vanilla, err := catalog.Vanilla(ctx)
	if err != nil {
		t.Fatalf("Vanilla() error = %v", err)
	}
	if len(vanilla) < 100 {
		t.Fatalf("Vanilla() returned %d versions", len(vanilla))
	}
	latest := vanilla[0]
	jar, err := catalog.VanillaServer(ctx, latest.ID)
	if err != nil {
		t.Fatalf("VanillaServer(%q) error = %v", latest.ID, err)
	}
	if jar.URL == "" || jar.SHA1 == "" || jar.Size == 0 {
		t.Fatalf("VanillaServer(%q) = %+v", latest.ID, jar)
	}
	t.Logf("vanilla %s: %d bytes, java %d", latest.ID, jar.Size, jar.Java)

	paper, err := catalog.Paper(ctx)
	if err != nil {
		t.Fatalf("Paper() error = %v", err)
	}
	if len(paper) < 10 {
		t.Fatalf("Paper() returned %d versions", len(paper))
	}
	stable := paper[0]
	build, err := catalog.PaperServer(ctx, stable.ID)
	if err != nil {
		t.Fatalf("PaperServer(%q) error = %v", stable.ID, err)
	}
	if build.URL == "" || build.SHA256 == "" {
		t.Fatalf("PaperServer(%q) = %+v", stable.ID, build)
	}
	if build.Java == 0 {
		t.Errorf("PaperServer(%q) has no Java major, want it from the manifest", stable.ID)
	}
	t.Logf("paper %s: %d bytes, java %d", stable.ID, build.Size, build.Java)
}

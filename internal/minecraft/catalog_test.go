package minecraft

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// fakeFetcher serves fixtures by URL and records what was asked for.
type fakeFetcher struct {
	bodies map[string]string
	asked  []string
}

func (f *fakeFetcher) Get(_ context.Context, url string) ([]byte, error) {
	f.asked = append(f.asked, url)
	body, ok := f.bodies[url]
	if !ok {
		return nil, fmt.Errorf("unexpected url %s", url)
	}
	return []byte(body), nil
}

// fixture reads one file from testdata.
func fixture(t *testing.T, name string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// newFake returns a fetcher wired to the shipped fixtures.
func newFake(t *testing.T) *fakeFetcher {
	t.Helper()
	return &fakeFetcher{bodies: map[string]string{
		manifestURL: fixture(t, "version_manifest.json"),
		paperURL:    fixture(t, "paper-versions.json"),
		"https://example.invalid/versions/26.3.json":   fixture(t, "vanilla-26.3.json"),
		"https://example.invalid/versions/b1.7.3.json": fixture(t, "vanilla-b1.7.3.json"),
		"https://example.invalid/versions/26.2.json":   `{"downloads":{}}`,
		paperURL + "/versions/26.3/builds":             fixture(t, "paper-builds-26.3.json"),
		paperURL + "/versions/1.20/builds":             `[]`,
	}}
}

// covers the manifest order and the channel of each release
func TestCatalogVanilla(t *testing.T) {
	t.Parallel()

	got, err := NewCatalog(newFake(t)).Vanilla(context.Background())
	if err != nil {
		t.Fatalf("Vanilla() error = %v", err)
	}

	ids := make([]string, 0, len(got))
	for _, v := range got {
		ids = append(ids, v.ID)
	}
	want := []string{"26.4-rc-1", "26.3", "26.2", "b1.7.3"}
	if !slices.Equal(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	if got[1].Channel != ChannelRelease || got[0].Channel != ChannelSnapshot || got[3].Channel != ChannelOld {
		t.Errorf("channels = %q, %q, %q", got[0].Channel, got[1].Channel, got[3].Channel)
	}
	if got[0].Publisher != PublisherVanilla {
		t.Errorf("publisher = %q, want %q", got[0].Publisher, PublisherVanilla)
	}
}

// covers Paper's grouped list flattened in file order, not map order
func TestCatalogPaper(t *testing.T) {
	t.Parallel()

	got, err := NewCatalog(newFake(t)).Paper(context.Background())
	if err != nil {
		t.Fatalf("Paper() error = %v", err)
	}

	ids := make([]string, 0, len(got))
	for _, v := range got {
		ids = append(ids, v.ID)
	}
	want := []string{"26.3", "26.3-rc-3", "26.1.2", "26.1.1", "1.21.11", "1.21.10", "1.21.9"}
	if !slices.Equal(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	if got[1].Channel != ChannelPrerelease || got[0].Channel != ChannelRelease {
		t.Errorf("channels = %q, %q", got[0].Channel, got[1].Channel)
	}
}

// covers the server jar and its checksum
func TestCatalogVanillaServer(t *testing.T) {
	t.Parallel()

	got, err := NewCatalog(newFake(t)).VanillaServer(context.Background(), "26.3")
	if err != nil {
		t.Fatalf("VanillaServer() error = %v", err)
	}
	if want := "https://example.invalid/objects/server-26.3.jar"; got.URL != want {
		t.Errorf("URL = %q, want %q", got.URL, want)
	}
	if got.SHA1 == "" || got.SHA256 != "" {
		t.Errorf("hashes = %q, %q; want sha1 only", got.SHA1, got.SHA256)
	}
	if got.Size != 51234567 {
		t.Errorf("Size = %d", got.Size)
	}
	if got.Java != 25 {
		t.Errorf("Java = %d, want 25", got.Java)
	}
}

// covers a version that exists without a server jar
func TestCatalogVanillaServerWithoutJar(t *testing.T) {
	t.Parallel()

	_, err := NewCatalog(newFake(t)).VanillaServer(context.Background(), "b1.7.3")
	if !errors.Is(err, ErrNoServerJar) {
		t.Fatalf("error = %v, want %v", err, ErrNoServerJar)
	}
}

// covers an unknown version
func TestCatalogVanillaServerUnknown(t *testing.T) {
	t.Parallel()

	_, err := NewCatalog(newFake(t)).VanillaServer(context.Background(), "9.9.9")
	if !errors.Is(err, ErrVersionNotFound) {
		t.Fatalf("error = %v, want %v", err, ErrVersionNotFound)
	}
}

// covers the newest stable build winning over an experimental one
func TestCatalogPaperServer(t *testing.T) {
	t.Parallel()

	got, err := NewCatalog(newFake(t)).PaperServer(context.Background(), "26.3")
	if err != nil {
		t.Fatalf("PaperServer() error = %v", err)
	}
	if want := "https://example.invalid/objects/paper-26.3-133.jar"; got.URL != want {
		t.Errorf("URL = %q, want %q", got.URL, want)
	}
	if got.SHA256 == "" || got.SHA1 != "" {
		t.Errorf("hashes = %q, %q; want sha256 only", got.SHA256, got.SHA1)
	}
	if got.Java != 25 {
		t.Errorf("Java = %d, want the Vanilla release's 25", got.Java)
	}
}

// covers a version Paper lists no build for
func TestCatalogPaperServerNoBuilds(t *testing.T) {
	t.Parallel()

	_, err := NewCatalog(newFake(t)).PaperServer(context.Background(), "1.20")
	if !errors.Is(err, ErrVersionNotFound) {
		t.Fatalf("error = %v, want %v", err, ErrVersionNotFound)
	}
}

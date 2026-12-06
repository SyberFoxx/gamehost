package minecraft

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/syberfoxx/gamehost/internal/atomicfile"
)

// clientAgent identifies gamehost to the public APIs. Modrinth rejects
// requests that do not name their client.
const clientAgent = "gamehost (github.com/syberfoxx/gamehost)"

// maxBody caps one catalog response. The manifest and a build list are far
// smaller; the cap only stops a wrong URL from filling memory.
const maxBody = 16 << 20

// HTTPFetcher reads a catalog over the network.
type HTTPFetcher struct {
	// Client is optional; a nil client gets a 20 second timeout.
	Client *http.Client
}

// Get returns the body behind url.
func (h HTTPFetcher) Get(ctx context.Context, url string) ([]byte, error) {
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", url, err)
	}
	req.Header.Set("User-Agent", clientAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("get %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("get %s: %s", url, resp.Status)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	return body, nil
}

// Post sends a JSON body and returns the response.
func (h HTTPFetcher) Post(ctx context.Context, url string, body []byte) ([]byte, error) {
	client := h.Client
	if client == nil {
		client = &http.Client{Timeout: 20 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("post %s: %w", url, err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", clientAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("post %s: %w", url, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("post %s: %s", url, resp.Status)
	}
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", url, err)
	}
	return answer, nil
}

// Cached keeps the last body of each URL on disk, so a machine without network
// still lists versions and installs. A cached body younger than TTL wins; an
// expired one is replaced, and stays as the fallback when the fetch fails.
type Cached struct {
	Next Fetcher
	Dir  string
	TTL  time.Duration
	// Now is optional; tests set it to move the clock.
	Now func() time.Time
}

// Get returns the cached body, the fresh one, or the stale copy if the fetch fails.
func (c Cached) Get(ctx context.Context, url string) ([]byte, error) {
	path := filepath.Join(c.Dir, cacheName(url))
	stale, readErr := os.ReadFile(path)
	if readErr == nil && c.fresh(path) {
		return stale, nil
	}

	body, fetchErr := c.Next.Get(ctx, url)
	if fetchErr != nil {
		if readErr == nil {
			return stale, nil
		}
		return nil, fetchErr
	}

	// A cache write never fails the read: the body is already in hand.
	if err := os.MkdirAll(c.Dir, 0o755); err == nil {
		_ = atomicfile.Replace(path, body, 0o644)
	}
	return body, nil
}

// fresh reports a cached body younger than the TTL.
func (c Cached) fresh(path string) bool {
	info, err := os.Stat(path)
	if err != nil {
		return false
	}
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	return now().Sub(info.ModTime()) < c.TTL
}

// cacheName turns a URL into a stable file name.
func cacheName(url string) string {
	sum := sha256.Sum256([]byte(url))
	return hex.EncodeToString(sum[:16]) + ".json"
}

// HTTPOpener streams a download over the network.
type HTTPOpener struct {
	// Client is optional; a nil client gets no overall timeout, because a
	// server jar is tens of megabytes and the context carries the deadline.
	Client *http.Client
}

// Open starts the download behind url.
func (o HTTPOpener) Open(ctx context.Context, url string) (io.ReadCloser, error) {
	client := o.Client
	if client == nil {
		client = &http.Client{}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	req.Header.Set("User-Agent", clientAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("download %s: %w", url, err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("download %s: %s", url, resp.Status)
	}
	return resp.Body, nil
}

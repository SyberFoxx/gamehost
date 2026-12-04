// Package minecraft adapts the Minecraft Java dedicated server.
package minecraft

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// Publishers that ship a server jar.
const (
	PublisherVanilla  = "vanilla"
	PublisherPaper    = "paper"
	PublisherFabric   = "fabric"
	PublisherNeoForge = "neoforge"
	PublisherForge    = "forge"
)

// Channels a version can belong to.
const (
	ChannelRelease    = "release"
	ChannelSnapshot   = "snapshot"
	ChannelPrerelease = "prerelease"
	ChannelOld        = "old"
)

// Catalog endpoints. Paper's v2 API is sunset (410); fill v3 is the live one.
const (
	manifestURL = "https://launchermeta.mojang.com/mc/game/version_manifest_v2.json"
	paperURL    = "https://fill.papermc.io/v3/projects/paper"
)

// ErrVersionNotFound reports a version the publisher does not list.
var ErrVersionNotFound = errors.New("version not found")

// ErrNoServerJar reports a version that exists but ships no server jar.
var ErrNoServerJar = errors.New("version has no server jar")

// Supported reports which of the given game versions a publisher has builds
// for. Fabric runs a Vanilla release and Paper has its own catalog, so every
// version is supported there; Forge and NeoForge answer from their metadata.
func (c Catalog) Supported(ctx context.Context, publisher string, games []string) (map[string]bool, error) {
	supported := make(map[string]bool, len(games))
	switch publisher {
	case PublisherForge:
		promos, err := c.forgePromos(ctx)
		if err != nil {
			return nil, err
		}
		for _, game := range games {
			supported[game] = promos[game+"-recommended"] != "" || promos[game+"-latest"] != ""
		}
	case PublisherNeoForge:
		modern, err := c.mavenVersions(ctx, neoForgeMaven)
		if err != nil {
			return nil, fmt.Errorf("read the NeoForge versions: %w", err)
		}
		legacy, err := c.mavenVersions(ctx, neoForgeLegacyMaven)
		if err != nil {
			return nil, fmt.Errorf("read the NeoForge versions: %w", err)
		}
		for _, game := range games {
			supported[game] = anyPrefix(modern, NeoForgePrefix(game)+".") ||
				anyPrefix(legacy, game+"-")
		}
	default:
		for _, game := range games {
			supported[game] = true
		}
	}
	return supported, nil
}

// anyPrefix reports whether one of the ids starts with prefix.
func anyPrefix(ids []string, prefix string) bool {
	for _, id := range ids {
		if strings.HasPrefix(id, prefix) {
			return true
		}
	}
	return false
}

// Version is one server version a player can choose.
type Version struct {
	ID        string `json:"id"`
	Publisher string `json:"publisher"`
	Channel   string `json:"channel"`
}

// Artifact is a server jar that the catalog points at. A publisher signs with
// one hash or the other, so exactly one of SHA1 and SHA256 is set. Java is the
// major version the release needs, or zero when the publisher does not say.
type Artifact struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA1   string `json:"sha1,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Java   int    `json:"java,omitempty"`
}

// Fetcher returns the body behind one URL. The catalog never opens a socket
// itself, so a test reads fixtures and an offline machine reads its cache.
type Fetcher interface {
	Get(ctx context.Context, url string) ([]byte, error)
}

// Catalog lists the server versions of each publisher and the jar of one version.
type Catalog struct {
	fetch Fetcher
}

// NewCatalog returns a catalog that reads through fetch.
func NewCatalog(fetch Fetcher) Catalog {
	return Catalog{fetch: fetch}
}

// Vanilla lists the Vanilla server versions, newest first.
func (c Catalog) Vanilla(ctx context.Context) ([]Version, error) {
	body, err := c.fetch.Get(ctx, manifestURL)
	if err != nil {
		return nil, fmt.Errorf("read the Mojang manifest: %w", err)
	}
	entries, err := decodeManifest(body)
	if err != nil {
		return nil, err
	}

	out := make([]Version, 0, len(entries))
	for _, entry := range entries {
		out = append(out, Version{
			ID:        entry.ID,
			Publisher: PublisherVanilla,
			Channel:   vanillaChannel(entry.Type),
		})
	}
	return out, nil
}

// Paper lists the Paper versions, newest first.
func (c Catalog) Paper(ctx context.Context) ([]Version, error) {
	body, err := c.fetch.Get(ctx, paperURL)
	if err != nil {
		return nil, fmt.Errorf("read the Paper versions: %w", err)
	}

	var doc struct {
		Versions json.RawMessage `json:"versions"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode the Paper versions: %w", err)
	}
	ids, err := orderedVersions(doc.Versions)
	if err != nil {
		return nil, err
	}

	out := make([]Version, 0, len(ids))
	for _, id := range ids {
		out = append(out, Version{
			ID:        id,
			Publisher: PublisherPaper,
			Channel:   paperChannel(id),
		})
	}
	return out, nil
}

// Java returns the major version one game release needs, whichever publisher
// ships a server for it.
func (c Catalog) Java(ctx context.Context, version string) (int, error) {
	return c.javaFor(ctx, version)
}

// Artifact returns the jar of one build by publisher name.
func (c Catalog) Artifact(ctx context.Context, publisher, version string) (Artifact, error) {
	switch publisher {
	case PublisherVanilla:
		return c.VanillaServer(ctx, version)
	case PublisherPaper:
		return c.PaperServer(ctx, version)
	default:
		return Artifact{}, fmt.Errorf("publisher %q has no catalog artifact; fabric is built by the installer", publisher)
	}
}

// VanillaServer returns the jar of one Vanilla version.
func (c Catalog) VanillaServer(ctx context.Context, version string) (Artifact, error) {
	body, err := c.fetch.Get(ctx, manifestURL)
	if err != nil {
		return Artifact{}, fmt.Errorf("read the Mojang manifest: %w", err)
	}
	entries, err := decodeManifest(body)
	if err != nil {
		return Artifact{}, err
	}

	var entry *manifestEntry
	for i := range entries {
		if entries[i].ID == version {
			entry = &entries[i]
			break
		}
	}
	if entry == nil {
		return Artifact{}, fmt.Errorf("%q: %w", version, ErrVersionNotFound)
	}

	body, err = c.fetch.Get(ctx, entry.URL)
	if err != nil {
		return Artifact{}, fmt.Errorf("read Vanilla %s: %w", version, err)
	}
	var doc struct {
		Downloads struct {
			Server *struct {
				URL  string `json:"url"`
				Size int64  `json:"size"`
				SHA1 string `json:"sha1"`
			} `json:"server"`
		} `json:"downloads"`
		JavaVersion struct {
			Major int `json:"majorVersion"`
		} `json:"javaVersion"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return Artifact{}, fmt.Errorf("decode Vanilla %s: %w", version, err)
	}
	if doc.Downloads.Server == nil || doc.Downloads.Server.URL == "" {
		return Artifact{}, fmt.Errorf("%q: %w", version, ErrNoServerJar)
	}
	return Artifact{
		URL:  doc.Downloads.Server.URL,
		Size: doc.Downloads.Server.Size,
		SHA1: doc.Downloads.Server.SHA1,
		Java: doc.JavaVersion.Major,
	}, nil
}

// PaperServer returns the newest stable build of one Paper version.
func (c Catalog) PaperServer(ctx context.Context, version string) (Artifact, error) {
	endpoint := fmt.Sprintf("%s/versions/%s/builds", paperURL, url.PathEscape(version))
	body, err := c.fetch.Get(ctx, endpoint)
	if err != nil {
		return Artifact{}, fmt.Errorf("read Paper %s builds: %w", version, err)
	}

	var builds []struct {
		ID        int    `json:"id"`
		Channel   string `json:"channel"`
		Downloads map[string]struct {
			URL       string `json:"url"`
			Size      int64  `json:"size"`
			Checksums struct {
				SHA256 string `json:"sha256"`
			} `json:"checksums"`
		} `json:"downloads"`
	}
	if err := json.Unmarshal(body, &builds); err != nil {
		return Artifact{}, fmt.Errorf("decode Paper %s builds: %w", version, err)
	}
	if len(builds) == 0 {
		return Artifact{}, fmt.Errorf("%q: %w", version, ErrVersionNotFound)
	}

	build := builds[0]
	for _, candidate := range builds {
		if candidate.Channel == "STABLE" {
			build = candidate
			break
		}
	}
	jar, ok := build.Downloads["server:default"]
	if !ok || jar.URL == "" {
		return Artifact{}, fmt.Errorf("Paper %s build %d: %w", version, build.ID, ErrNoServerJar)
	}
	// Paper's API says nothing about Java, but a Paper version shares its id
	// with the Vanilla release it forks, so the manifest answers for it.
	java, _ := c.javaFor(ctx, version)
	return Artifact{URL: jar.URL, Size: jar.Size, SHA256: jar.Checksums.SHA256, Java: java}, nil
}

// javaFor reads the Java major that one version needs. It returns zero when the
// manifest does not list the version or does not say.
func (c Catalog) javaFor(ctx context.Context, version string) (int, error) {
	body, err := c.fetch.Get(ctx, manifestURL)
	if err != nil {
		return 0, fmt.Errorf("read the Mojang manifest: %w", err)
	}
	entries, err := decodeManifest(body)
	if err != nil {
		return 0, err
	}
	for _, entry := range entries {
		if entry.ID != version {
			continue
		}
		body, err = c.fetch.Get(ctx, entry.URL)
		if err != nil {
			return 0, fmt.Errorf("read Vanilla %s: %w", version, err)
		}
		var doc struct {
			JavaVersion struct {
				Major int `json:"majorVersion"`
			} `json:"javaVersion"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			return 0, fmt.Errorf("decode Vanilla %s: %w", version, err)
		}
		return doc.JavaVersion.Major, nil
	}
	return 0, fmt.Errorf("%q: %w", version, ErrVersionNotFound)
}

// manifestEntry is one release in the Mojang manifest.
type manifestEntry struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	URL  string `json:"url"`
}

// decodeManifest reads the version list of the Mojang manifest, in file order.
func decodeManifest(body []byte) ([]manifestEntry, error) {
	var doc struct {
		Versions []manifestEntry `json:"versions"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode the Mojang manifest: %w", err)
	}
	return doc.Versions, nil
}

// orderedVersions flattens Paper's grouped version list, keeping the file order.
// A map would lose it, and the list is newest first by construction.
func orderedVersions(raw json.RawMessage) ([]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	tok, err := dec.Token()
	if err != nil {
		return nil, fmt.Errorf("decode the Paper versions: %w", err)
	}
	if delim, ok := tok.(json.Delim); !ok || delim != '{' {
		return nil, fmt.Errorf("decode the Paper versions: expected an object, got %v", tok)
	}

	var out []string
	for dec.More() {
		if _, err := dec.Token(); err != nil { // the major key, unused
			return nil, fmt.Errorf("decode the Paper versions: %w", err)
		}
		var ids []string
		if err := dec.Decode(&ids); err != nil {
			return nil, fmt.Errorf("decode the Paper versions: %w", err)
		}
		out = append(out, ids...)
	}
	return out, nil
}

// vanillaChannel maps the manifest type to a catalog channel.
func vanillaChannel(kind string) string {
	switch kind {
	case "release":
		return ChannelRelease
	case "snapshot":
		return ChannelSnapshot
	default:
		return ChannelOld
	}
}

// paperChannel marks the release candidates and pre-releases of Paper.
func paperChannel(id string) string {
	switch {
	case strings.Contains(id, "-rc"):
		return ChannelPrerelease
	case strings.Contains(id, "-pre"):
		return ChannelSnapshot
	default:
		return ChannelRelease
	}
}

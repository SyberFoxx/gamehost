package minecraft

import (
	"context"
	"encoding/json"
	"fmt"
)

// fabricMeta is the loader index Fabric publishes. The server jar it offers is
// a small launcher that downloads the Vanilla server on its first run, so the
// install must not expect a full server inside it.
const fabricMeta = "https://meta.fabricmc.net/v2"

// Loader is one Fabric loader build.
type Loader struct {
	Version string `json:"version"`
	Stable  bool   `json:"stable"`
}

// Loaders lists the Fabric loader builds of one game version, newest first.
func (c Catalog) Loaders(ctx context.Context, game string) ([]Loader, error) {
	body, err := c.fetch.Get(ctx, fabricMeta+"/versions/loader/"+game)
	if err != nil {
		return nil, fmt.Errorf("read Fabric loaders for %s: %w", game, err)
	}

	var doc []struct {
		Loader Loader `json:"loader"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode Fabric loaders for %s: %w", game, err)
	}
	out := make([]Loader, 0, len(doc))
	for _, entry := range doc {
		out = append(out, entry.Loader)
	}
	return out, nil
}

// StableLoader returns the newest stable loader of one game version.
func (c Catalog) StableLoader(ctx context.Context, game string) (string, error) {
	loaders, err := c.Loaders(ctx, game)
	if err != nil {
		return "", err
	}
	for _, loader := range loaders {
		if loader.Stable {
			return loader.Version, nil
		}
	}
	if len(loaders) > 0 {
		return loaders[0].Version, nil
	}
	return "", fmt.Errorf("no Fabric loader for %q: %w", game, ErrVersionNotFound)
}

// Installer returns the newest Fabric installer version.
func (c Catalog) Installer(ctx context.Context) (string, error) {
	body, err := c.fetch.Get(ctx, fabricMeta+"/versions/installer")
	if err != nil {
		return "", fmt.Errorf("read Fabric installer versions: %w", err)
	}

	var doc []struct {
		Version string `json:"version"`
		Stable  bool   `json:"stable"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return "", fmt.Errorf("decode Fabric installer versions: %w", err)
	}
	// The endpoint already lists the newest first; a stable one wins.
	for _, entry := range doc {
		if entry.Stable {
			return entry.Version, nil
		}
	}
	if len(doc) > 0 {
		return doc[0].Version, nil
	}
	return "", fmt.Errorf("Fabric publishes no installer: %w", ErrVersionNotFound)
}

// FabricServer returns the launcher jar of one Fabric server.
func (c Catalog) FabricServer(ctx context.Context, game, loader, installer string) (Artifact, error) {
	url := fmt.Sprintf("%s/versions/loader/%s/%s/%s/server/jar", fabricMeta, game, loader, installer)
	return Artifact{URL: url}, nil
}

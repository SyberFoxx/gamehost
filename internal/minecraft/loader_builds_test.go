package minecraft

import (
	"context"
	"errors"
	"strings"
	"testing"
)

// covers which Minecraft versions each loader publishes builds for
func TestSupported(t *testing.T) {
	t.Parallel()

	fetch := loaderFetcher{bodies: map[string]string{
		forgePromotions: `{"promos":{
			"1.20.1-recommended":"47.2.0",
			"1.20.1-latest":"47.3.0",
			"1.19.2-latest":"43.2.0"
		}}`,
		neoForgeMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>26.3.0.119</version>
</versions></versioning></metadata>`,
		neoForgeLegacyMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>1.20.1-47.1.106</version>
</versions></versioning></metadata>`,
	}}
	catalog := NewCatalog(fetch)
	games := []string{"26.3", "1.20.1", "1.19.2"}

	forge, err := catalog.Supported(context.Background(), PublisherForge, games)
	if err != nil {
		t.Fatalf("Supported(forge) error = %v", err)
	}
	if !forge["1.20.1"] || !forge["1.19.2"] || forge["26.3"] {
		t.Errorf("forge = %v, want 1.20.1 and 1.19.2", forge)
	}

	neo, err := catalog.Supported(context.Background(), PublisherNeoForge, games)
	if err != nil {
		t.Fatalf("Supported(neoforge) error = %v", err)
	}
	if !neo["26.3"] || !neo["1.20.1"] || neo["1.19.2"] {
		t.Errorf("neoforge = %v, want 26.3 and 1.20.1", neo)
	}

	// Fabric runs a Vanilla release, so it must not ask any catalog.
	empty := NewCatalog(loaderFetcher{bodies: map[string]string{}})
	fabric, err := empty.Supported(context.Background(), PublisherFabric, games)
	if err != nil {
		t.Fatalf("Supported(fabric) error = %v", err)
	}
	for _, game := range games {
		if !fabric[game] {
			t.Errorf("fabric %q = false", game)
		}
	}
}

// covers the Forge builds of one game, read from maven
func TestForgeVersions(t *testing.T) {
	t.Parallel()

	catalog := NewCatalog(loaderFetcher{bodies: map[string]string{
		forgeMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>1.20.1-47.2.0</version>
  <version>1.20.1-47.3.0</version>
  <version>1.19.2-43.2.0</version>
</versions></versioning></metadata>`,
	}})

	got, err := catalog.ForgeVersions(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("ForgeVersions() error = %v", err)
	}
	want := "47.2.0,47.3.0"
	if strings.Join(got, ",") != want {
		t.Errorf("versions = %v, want %s", got, want)
	}

	if _, err := catalog.ForgeVersions(context.Background(), "1.7.10"); !errors.Is(err, ErrVersionNotFound) {
		t.Errorf("error = %v, want %v", err, ErrVersionNotFound)
	}
}

// covers the default NeoForge build skipping the betas its maven publishes
func TestNeoForgeLatestSkipsBeta(t *testing.T) {
	t.Parallel()

	catalog := NewCatalog(loaderFetcher{bodies: map[string]string{
		neoForgeMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>26.3.0.119</version>
  <version>26.3.0.120-beta</version>
  <version>26.3.0.121-beta</version>
</versions></versioning></metadata>`,
		neoForgeLegacyMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions></versions></versioning></metadata>`,
	}})

	latest, err := catalog.NeoForgeLatest(context.Background(), "26.3")
	if err != nil {
		t.Fatalf("NeoForgeLatest() error = %v", err)
	}
	if latest != "26.3.0.119" {
		t.Errorf("latest = %q, want the newest stable build", latest)
	}
}

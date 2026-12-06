package minecraft

import (
	"archive/zip"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writePack writes one .mrpack with an index and optional override files.
func writePack(t *testing.T, index string, overrides map[string]string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "pack.mrpack")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	add := func(name, body string) {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	add("modrinth.index.json", index)
	for name, body := range overrides {
		add(name, body)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// covers importing the jars and the overrides of a pack
func TestImportPack(t *testing.T) {
	t.Parallel()

	body := "jar-bytes"
	sum := sha512.Sum512([]byte(body))
	hash := hex.EncodeToString(sum[:])
	index := fmt.Sprintf(`{"game":"minecraft","files":[
		{"path":"mods/jei.jar","hashes":{"sha512":%q},"env":{"server":"required"},"downloads":["https://cdn/jei.jar"]},
		{"path":"mods/sodium.jar","hashes":{"sha512":%q},"env":{"server":"unsupported"},"downloads":["https://cdn/sodium.jar"]},
		{"path":"resourcepacks/x.zip","hashes":{"sha512":%q},"downloads":["https://cdn/x.zip"]}
	],"dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15.0"}}`, hash, hash, hash)

	pack := writePack(t, index, map[string]string{
		"overrides/config/jei.toml":           "enabled = true",
		"client-overrides/config/client.toml": "client = true",
		"client-overrides/mods/sodium.jar":    "client-mod",
		"server-overrides/config/server.toml": "server = true",
	})
	inst := modTestInstance(t, PublisherFabric, "1.20.1", "0.15.0")
	runner := Runner{Open: bodyOpener{"https://cdn/jei.jar": body}.Open}

	result, err := runner.ImportPack(context.Background(), inst, pack)
	if err != nil {
		t.Fatalf("ImportPack() error = %v", err)
	}
	if len(result.Installed) != 1 || result.Installed[0] != "jei.jar" {
		t.Errorf("installed = %v", result.Installed)
	}
	if len(result.Skipped) != 1 || !strings.Contains(result.Skipped[0], "client-only") {
		t.Errorf("skipped = %v", result.Skipped)
	}
	for _, want := range []string{"config/client.toml", "config/jei.toml", "config/server.toml"} {
		if !slices.Contains(result.Overrides, want) {
			t.Errorf("overrides = %v, missing %s", result.Overrides, want)
		}
	}
	if slices.Contains(result.Overrides, "mods/sodium.jar") {
		t.Errorf("a client-only mod was extracted: %v", result.Overrides)
	}
	clientOnly := false
	for _, note := range result.Notes {
		if strings.Contains(note, "sodium.jar") {
			clientOnly = true
		}
	}
	if !clientOnly {
		t.Errorf("notes = %v, want the skipped client mod", result.Notes)
	}
	if got, err := os.ReadFile(filepath.Join(inst.DataDir, "config", "jei.toml")); err != nil || string(got) != "enabled = true" {
		t.Errorf("override = %q, %v", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(inst.DataDir, "mods", "jei.jar")); err != nil || string(got) != body {
		t.Errorf("jar = %q, %v", got, err)
	}

	// A second import finds the same hash and downloads nothing.
	result, err = runner.ImportPack(context.Background(), inst, pack)
	if err != nil {
		t.Fatalf("second ImportPack() error = %v", err)
	}
	if len(result.Installed) != 0 || len(result.Skipped) != 2 {
		t.Errorf("second import: installed %v, skipped %v", result.Installed, result.Skipped)
	}
}

// covers the pack refusing another game or loader
func TestImportPackMismatch(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherFabric, "1.20.1", "0.15.0")

	cases := map[string]string{
		"game":   `{"game":"minecraft","files":[],"dependencies":{"minecraft":"1.21.1","fabric-loader":"0.15.0"}}`,
		"loader": `{"game":"minecraft","files":[],"dependencies":{"minecraft":"1.20.1","forge":"47.2.0"}}`,
		"build":  `{"game":"minecraft","files":[],"dependencies":{"minecraft":"1.20.1","fabric-loader":"0.16.0"}}`,
	}
	for name, index := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pack := writePack(t, index, nil)
			if _, err := (Runner{}).ImportPack(context.Background(), inst, pack); err == nil {
				t.Fatalf("ImportPack accepted a mismatched %s", name)
			}
		})
	}
}

// covers a download the index cannot describe
func TestImportPackMissingHash(t *testing.T) {
	t.Parallel()

	index := `{"game":"minecraft","files":[
		{"path":"mods/broken.jar","hashes":{},"downloads":["https://cdn/broken.jar"]}
	],"dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15.0"}}`
	pack := writePack(t, index, nil)
	inst := modTestInstance(t, PublisherFabric, "1.20.1", "0.15.0")

	result, err := (Runner{}).ImportPack(context.Background(), inst, pack)
	if err != nil {
		t.Fatalf("ImportPack() error = %v", err)
	}
	if len(result.Failed) != 1 || !strings.Contains(result.Failed[0], "sha512") {
		t.Errorf("failed = %v", result.Failed)
	}
}

// covers an override trying to leave the data directory
func TestImportPackRejectsEscapingOverride(t *testing.T) {
	t.Parallel()

	index := `{"game":"minecraft","files":[],"dependencies":{"minecraft":"1.20.1","fabric-loader":"0.15.0"}}`
	pack := writePack(t, index, map[string]string{"overrides/../escape.txt": "no"})
	inst := modTestInstance(t, PublisherFabric, "1.20.1", "0.15.0")

	result, err := (Runner{}).ImportPack(context.Background(), inst, pack)
	if err != nil {
		t.Fatalf("ImportPack() error = %v", err)
	}
	if len(result.Overrides) != 0 {
		t.Errorf("overrides = %v", result.Overrides)
	}
	if _, err := os.Stat(filepath.Join(inst.DataDir, "..", "escape.txt")); !os.IsNotExist(err) {
		t.Errorf("the override escaped: %v", err)
	}
}

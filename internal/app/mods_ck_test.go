package app

import (
	"archive/zip"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/store"
)

// corekeeperMod writes one Core Keeper mod zip and returns its path.
func corekeeperMod(t *testing.T, name, version string, files map[string]string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "mod.zip")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(out)
	entries := map[string]string{"ModManifest.json": `{"name":"` + name + `","version":"` + version + `"}`}
	for key, body := range files {
		entries[key] = body
	}
	for key, body := range entries {
		entry, err := writer.Create(key)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(entry, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

// covers adding, listing, refusing and removing a Core Keeper mod
func TestCoreKeeperModsCommands(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())

	if _, err := runArgs(t, "create", "ck", "--max-players", "4", "--world-name", "Cueva"); err != nil {
		t.Fatalf("create: %v", err)
	}
	layout := store.New(os.Getenv("GAMEHOST_HOME")).Layout("ck")
	modsDir := filepath.Join(layout.Files, "CoreKeeperServer_Data", "StreamingAssets", "Mods")

	path := corekeeperMod(t, "CoreLib", "1.2.3", map[string]string{"CoreLib.dll": "binary"})
	out, err := runArgs(t, "mods", "add", "ck", path)
	if err != nil {
		t.Fatalf("mods add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added CoreLib 1.2.3 -> CoreLib") {
		t.Errorf("mods add output:\n%s", out)
	}
	if !strings.Contains(out, "client-only") {
		t.Errorf("mods add did not carry the caveat:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(modsDir, "CoreLib", "CoreLib.dll")); err != nil {
		t.Errorf("the mod did not land in the mods folder: %v", err)
	}

	out, err = runArgs(t, "mods", "list", "ck", "--offline")
	if err != nil {
		t.Fatalf("mods list: %v\n%s", err, out)
	}
	for _, want := range []string{"FILE", "CoreLib", "1.2.3", "unknown", "ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("mods list output missing %q:\n%s", want, out)
		}
	}

	// The version comes from the file; the flag would contradict it.
	if _, err := runArgs(t, "mods", "add", "ck", path, "--version", "9"); err == nil ||
		!strings.Contains(err.Error(), "--version") {
		t.Errorf("mods add --version error = %v", err)
	}

	// The game has no index, update check or pack import, and says so.
	if _, err := runArgs(t, "mods", "search", "ck", "qol"); err == nil ||
		!strings.Contains(err.Error(), "no mod search") {
		t.Errorf("mods search error = %v", err)
	}
	if _, err := runArgs(t, "mods", "outdated", "ck"); err == nil ||
		!strings.Contains(err.Error(), "no mod update check") {
		t.Errorf("mods outdated error = %v", err)
	}
	if _, err := runArgs(t, "mods", "import", "ck", path); err == nil ||
		!strings.Contains(err.Error(), "no pack import") {
		t.Errorf("mods import error = %v", err)
	}

	out, err = runArgs(t, "mods", "remove", "ck", "CoreLib")
	if err != nil {
		t.Fatalf("mods remove: %v\n%s", err, out)
	}
	if !strings.Contains(out, "removed CoreLib") {
		t.Errorf("mods remove output = %q", out)
	}
	out, err = runArgs(t, "mods", "list", "ck", "--offline")
	if err != nil {
		t.Fatalf("mods list after remove: %v", err)
	}
	if strings.Contains(out, "CoreLib") {
		t.Errorf("the mod survived the removal:\n%s", out)
	}
	if !strings.Contains(out, "no mods installed") {
		t.Errorf("empty list output:\n%s", out)
	}
}

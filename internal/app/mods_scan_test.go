package app

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeTestJar creates a jar holding one fabric.mod.json.
func writeTestJar(t *testing.T, dir, name, manifest string) {
	t.Helper()

	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	writer := zip.NewWriter(file)
	entry, err := writer.Create("fabric.mod.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

// covers a scan naming the mod, its side and what blocks it
func TestModsScan(t *testing.T) {
	// t.Setenv forbids t.Parallel.
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	folder := t.TempDir()
	writeTestJar(t, folder, "sodium.jar", `{
		"id": "sodium", "name": "Sodium", "version": "0.6.0", "environment": "client",
		"depends": {"minecraft": "~26.3", "fabric-api": "*"}
	}`)

	out, err := runArgs(t, "mods", "scan", folder, "--offline", "--mc-version", "1.21.1")
	if err != nil {
		t.Fatalf("mods scan error = %v\n%s", err, out)
	}
	for _, want := range []string{"Sodium", "client", "cannot run", "fabric-api"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}

// covers a mod that fits, so the scan says so instead of staying silent
func TestModsScanCompatible(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	folder := t.TempDir()
	writeTestJar(t, folder, "lithium.jar", `{
		"id": "lithium", "name": "Lithium", "version": "0.15.0", "environment": "server",
		"depends": {"minecraft": "26.3", "java": ">=21"}
	}`)

	out, err := runArgs(t, "mods", "scan", folder, "--offline", "--mc-version", "26.3", "--loader", "0.20.1", "--java", "25")
	if err != nil {
		t.Fatalf("mods scan error = %v\n%s", err, out)
	}
	if !strings.Contains(out, "no blockers for this server") {
		t.Errorf("output = %s", out)
	}
}

// covers filtering by the side a pack is meant for
func TestModsScanSide(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	folder := t.TempDir()
	writeTestJar(t, folder, "sodium.jar", `{"id": "sodium", "name": "Sodium", "environment": "client"}`)
	writeTestJar(t, folder, "lithium.jar", `{"id": "lithium", "name": "Lithium", "environment": "server"}`)

	out, err := runArgs(t, "mods", "scan", folder, "--offline", "--side", "server")
	if err != nil {
		t.Fatalf("mods scan error = %v\n%s", err, out)
	}
	if strings.Contains(out, "Sodium") {
		t.Errorf("the server view shows a client mod:\n%s", out)
	}
	if !strings.Contains(out, "Lithium") {
		t.Errorf("the server view hides a server mod:\n%s", out)
	}
}

// packEntry reports whether one archive holds an entry.
func packEntry(t *testing.T, path, name string) bool {
	t.Helper()

	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	for _, file := range reader.File {
		if file.Name == name {
			return true
		}
	}
	return false
}

// covers asking about a mod nobody could place before writing the pack
func TestModsPackAsksAboutUnknown(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	folder := t.TempDir()
	writeTestJar(t, folder, "mystery.jar", `{"id": "mystery", "name": "Mystery", "version": "1.0"}`)
	out := t.TempDir()

	stdout, err := runArgsIn(t, "y\n", "mods", "pack", folder,
		"--offline", "--mc-version", "26.3", "--format", "zip", "--include", "server",
		"--out", out, "--name", "amigos")
	if err != nil {
		t.Fatalf("mods pack error = %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "have no side") {
		t.Errorf("the question was not asked:\n%s", stdout)
	}
	if !packEntry(t, filepath.Join(out, "amigos.zip"), "mods/mystery.jar") {
		t.Error("the answer yes did not include the mod")
	}
}

// covers the mod staying out when the answer is no
func TestModsPackSkipsUnknownOnNo(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	folder := t.TempDir()
	writeTestJar(t, folder, "mystery.jar", `{"id": "mystery", "name": "Mystery", "version": "1.0"}`)
	out := t.TempDir()

	// Every mod stays out, so the folder alone cannot say which loader it is
	// for; the publisher names it, and the pack still says so.
	if _, err := runArgsIn(t, "n\n", "mods", "pack", folder,
		"--offline", "--mc-version", "26.3", "--mc-publisher", "fabric", "--format", "zip", "--include", "server",
		"--out", out, "--name", "amigos"); err != nil {
		t.Fatalf("mods pack error = %v", err)
	}
	if packEntry(t, filepath.Join(out, "amigos.zip"), "mods/mystery.jar") {
		t.Error("the answer no still included the mod")
	}
}

// writeTomlTestJar writes a jar whose manifest is a Forge mods.toml.
func writeTomlTestJar(t *testing.T, dir, name, manifest string) {
	t.Helper()

	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	writer := zip.NewWriter(file)
	entry, err := writer.Create("META-INF/mods.toml")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

// covers an offline scan naming the mods whose manifest declares no side
func TestModsScanOfflineNotesMissingSides(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	folder := t.TempDir()
	writeTomlTestJar(t, folder, "jei.jar", `modLoader="javafml"
loaderVersion="[51,)"
[[mods]]
modId="jei"
version="1.0.0"
[[dependencies.jei]]
    modId="minecraft"
    mandatory=true
    versionRange="[26.3]"
`)

	stdout, err := runArgs(t, "mods", "scan", folder, "--offline", "--mc-version", "26.3", "--mc-publisher", "forge")
	if err != nil {
		t.Fatalf("mods scan error = %v\n%s", err, stdout)
	}
	if !strings.Contains(stdout, "declare no side") {
		t.Errorf("the scan did not warn about the missing side:\n%s", stdout)
	}
}

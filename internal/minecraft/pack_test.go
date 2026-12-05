package minecraft

import (
	"archive/zip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// packMods scans a folder holding one client and one server jar.
func packMods(t *testing.T, dir string) []Mod {
	t.Helper()
	writeJar(t, dir, "sodium.jar", clientManifest)
	writeJar(t, dir, "lithium.jar", serverManifest)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	for i := range mods {
		if mods[i].ID == "lithium" {
			mods[i].Remote = &Remote{
				URL:    "https://cdn.invalid/lithium.jar",
				SHA1:   strings.Repeat("a", 40),
				SHA512: strings.Repeat("b", 128),
				Size:   900,
			}
		}
	}
	return mods
}

// entries lists the names inside one archive.
func entries(t *testing.T, path string) []string {
	t.Helper()
	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()

	names := make([]string, 0, len(reader.File))
	for _, file := range reader.File {
		names = append(names, file.Name)
	}
	return names
}

// covers a plain pack carrying only the server mods and a readme
func TestBuildPackZipServer(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	mods := packMods(t, folder)
	result, err := BuildPack(PackRequest{
		Name: "amigos", Game: "26.3", Loader: "0.20.1",
		Format: PackZip, Include: IncludeServer,
		Folder: folder, OutDir: t.TempDir(), Mods: mods,
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	if result.Mods != 1 {
		t.Fatalf("mods = %d, want the server one only", result.Mods)
	}

	names := entries(t, result.Path)
	for _, want := range []string{"mods/lithium.jar", "LEEME.txt"} {
		if !contains(names, want) {
			t.Errorf("archive missing %q: %v", want, names)
		}
	}
	if contains(names, "mods/sodium.jar") {
		t.Errorf("a client mod travelled to a server pack: %v", names)
	}
	if !strings.HasSuffix(result.Path, "amigos.zip") {
		t.Errorf("path = %q", result.Path)
	}
}

// covers the Modrinth index pointing at downloads and embedding local jars
func TestBuildPackMrpackAll(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	mods := packMods(t, folder)
	result, err := BuildPack(PackRequest{
		Name: "amigos", Game: "26.3", Loader: "0.20.1",
		Format: PackMrpack, Include: IncludeAll,
		Folder: folder, OutDir: t.TempDir(), Mods: mods,
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	if result.Embedded != 1 {
		t.Errorf("embedded = %d, want the jar without a download", result.Embedded)
	}

	reader, err := zip.OpenReader(result.Path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()

	var index []byte
	for _, file := range reader.File {
		if file.Name == "modrinth.index.json" {
			rc, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			index, err = io.ReadAll(rc)
			_ = rc.Close()
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	if index == nil {
		t.Fatal("the pack has no modrinth.index.json")
	}

	var doc struct {
		FormatVersion int `json:"formatVersion"`
		Files         []struct {
			Path      string            `json:"path"`
			Downloads []string          `json:"downloads"`
			Env       map[string]string `json:"env"`
		} `json:"files"`
		Dependencies map[string]string `json:"dependencies"`
	}
	if err := json.Unmarshal(index, &doc); err != nil {
		t.Fatalf("index: %v\n%s", err, index)
	}
	if doc.FormatVersion != 1 {
		t.Errorf("formatVersion = %d", doc.FormatVersion)
	}
	if doc.Dependencies["minecraft"] != "26.3" || doc.Dependencies["fabric-loader"] != "0.20.1" {
		t.Errorf("dependencies = %v", doc.Dependencies)
	}
	if len(doc.Files) != 1 {
		t.Fatalf("files = %d, want the one with a download", len(doc.Files))
	}
	if doc.Files[0].Path != "mods/lithium.jar" || len(doc.Files[0].Downloads) != 1 {
		t.Errorf("file = %+v", doc.Files[0])
	}
	if doc.Files[0].Env["server"] != "required" || doc.Files[0].Env["client"] != "unsupported" {
		t.Errorf("env = %v", doc.Files[0].Env)
	}

	names := entries(t, result.Path)
	if !contains(names, "overrides/mods/sodium.jar") {
		t.Errorf("the local jar was not embedded: %v", names)
	}
}

// covers a mod nobody could classify staying out of a one sided pack
func TestSelectModsUnknown(t *testing.T) {
	t.Parallel()

	mods := []Mod{
		{File: "a.jar", ID: "a", Environment: ""},
		{File: "b.jar", ID: "b", Environment: EnvClient},
	}
	if got := SelectMods(mods, IncludeClient, false); len(got) != 1 || got[0].ID != "b" {
		t.Errorf("client = %v, want only the classified one", got)
	}
	if got := SelectMods(mods, IncludeAll, false); len(got) != 2 {
		t.Errorf("all = %v, want both", got)
	}
}

// contains reports whether a list holds a value.
func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

// covers copying the config folder that sits next to the jars
func TestBuildPackCarriesConfig(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	mods := packMods(t, folder)
	config := filepath.Join(folder, "config")
	if err := os.MkdirAll(config, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "sodium-options.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := BuildPack(PackRequest{
		Name: "amigos", Game: "26.3", Format: PackZip, Include: IncludeAll,
		Folder: folder, OutDir: t.TempDir(), Mods: mods,
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	if names := entries(t, result.Path); !contains(names, "config/sodium-options.json") {
		t.Errorf("config was not copied: %v", names)
	}
}

// covers the dependency key each loader uses in a Modrinth pack
func TestBuildPackLoaderDependency(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		LoaderFabric:   "fabric-loader",
		LoaderNeoForge: "neoforge",
		LoaderForge:    "forge",
	}
	for loader, key := range cases {
		dir := t.TempDir()
		writeJar(t, dir, "mod.jar", clientManifest)
		mods, err := ScanDir(dir)
		if err != nil {
			t.Fatal(err)
		}
		mods[0].Loader = loader

		result, err := BuildPack(PackRequest{
			Name: "pack", Game: "26.3", Loader: "1.2.3", LoaderKind: loader,
			Format: PackMrpack, Include: IncludeAll, Folder: dir, OutDir: t.TempDir(), Mods: mods,
		})
		if err != nil {
			t.Fatalf("%s: %v", loader, err)
		}
		if deps := mrpackDependencies(t, result.Path); deps[key] != "1.2.3" {
			t.Errorf("%s dependencies = %v, want %s", loader, deps, key)
		}
	}
}

// mrpackDependencies reads the dependencies of a written pack.
func mrpackDependencies(t *testing.T, path string) map[string]string {
	t.Helper()

	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()

	for _, file := range reader.File {
		if file.Name != "modrinth.index.json" {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			Dependencies map[string]string `json:"dependencies"`
		}
		if err := json.Unmarshal(body, &doc); err != nil {
			t.Fatal(err)
		}
		return doc.Dependencies
	}
	t.Fatal("no modrinth.index.json")
	return nil
}

// covers a folder mixing loaders being refused
func TestDetectLoaderMixed(t *testing.T) {
	t.Parallel()

	_, err := DetectLoader([]Mod{{Loader: LoaderForge}, {Loader: LoaderNeoForge}})
	if err == nil || !strings.Contains(err.Error(), "mixes") {
		t.Fatalf("error = %v, want a mixed-loader refusal", err)
	}
}

// zipEntry reads one text entry from a written pack.
func zipEntry(t *testing.T, path, name string) string {
	t.Helper()

	reader, err := zip.OpenReader(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()

	for _, file := range reader.File {
		if file.Name != name {
			continue
		}
		rc, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	t.Fatalf("no %s in %s", name, path)
	return ""
}

// covers a folder whose loader nobody can tell: the pack is refused
func TestBuildPackRefusesUnknownLoader(t *testing.T) {
	t.Parallel()

	_, err := BuildPack(PackRequest{
		Name: "pack", Game: "26.3", Format: PackMrpack, Include: IncludeAll,
		OutDir: t.TempDir(), Mods: []Mod{{File: "notes.txt"}},
	})
	if err == nil || !strings.Contains(err.Error(), "loader") {
		t.Fatalf("error = %v, want a refusal that names the loader", err)
	}
}

// covers an .mrpack with no loader version: the launcher cannot install it
func TestBuildPackMrpackNeedsLoaderVersion(t *testing.T) {
	t.Parallel()

	_, err := BuildPack(PackRequest{
		Name: "pack", Game: "26.3", Format: PackMrpack, Include: IncludeAll,
		LoaderKind: LoaderNeoForge, OutDir: t.TempDir(),
	})
	if err == nil || !strings.Contains(err.Error(), "loader") {
		t.Fatalf("error = %v, want a refusal that names the loader version", err)
	}

	// A zip still works, because a person installs the loader by hand.
	result, err := BuildPack(PackRequest{
		Name: "pack", Game: "26.3", Format: PackZip, Include: IncludeAll,
		LoaderKind: LoaderNeoForge, OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	if readme := zipEntry(t, result.Path, "LEEME.txt"); !strings.Contains(readme, "NeoForge") {
		t.Errorf("readme does not name the loader:\n%s", readme)
	}
}

// covers the loader coming from the publisher instead of being guessed
func TestBuildPackLoaderKindFromRequest(t *testing.T) {
	t.Parallel()

	result, err := BuildPack(PackRequest{
		Name: "pack", Game: "26.3", Format: PackMrpack, Include: IncludeAll,
		LoaderKind: LoaderForge, Loader: "66.1.9", OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	deps := mrpackDependencies(t, result.Path)
	if deps["forge"] != "66.1.9" {
		t.Errorf("dependencies = %v, want forge 66.1.9", deps)
	}
	if _, ok := deps["fabric-loader"]; ok {
		t.Errorf("dependencies = %v, want no fabric-loader", deps)
	}
}

// covers a jar of another loader inside a pack that names one
func TestBuildPackRejectsWrongLoaderJar(t *testing.T) {
	t.Parallel()

	_, err := BuildPack(PackRequest{
		Name: "pack", Game: "26.3", Format: PackMrpack, Include: IncludeAll,
		LoaderKind: LoaderForge, Loader: "66.1.9", OutDir: t.TempDir(),
		Mods: []Mod{{File: "jei.jar", Loader: LoaderNeoForge}},
	})
	if err == nil || !strings.Contains(err.Error(), "NeoForge") {
		t.Fatalf("error = %v, want a refusal that names the jar loader", err)
	}
}

// covers a Fabric pack keeping the loader name its readme always carried
func TestBuildPackFabricReadme(t *testing.T) {
	t.Parallel()

	result, err := BuildPack(PackRequest{
		Name: "pack", Game: "26.3", Format: PackZip, Include: IncludeAll,
		LoaderKind: LoaderFabric, Loader: "0.20.1", OutDir: t.TempDir(),
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	readme := zipEntry(t, result.Path, "LEEME.txt")
	if !strings.Contains(readme, "Minecraft 26.3 con Fabric Loader 0.20.1") {
		t.Errorf("readme changed for Fabric:\n%s", readme)
	}
}

// covers writing the zip and the mrpack in one run
func TestBuildPackBoth(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	mods := packMods(t, folder)
	out := t.TempDir()
	result, err := BuildPack(PackRequest{
		Name: "amigos", Game: "26.3", Loader: "0.20.1",
		Format: PackBoth, Include: IncludeAll,
		Folder: folder, OutDir: out, Mods: mods,
	})
	if err != nil {
		t.Fatalf("BuildPack() error = %v", err)
	}
	if len(result.Paths) != 2 {
		t.Fatalf("paths = %v, want the zip and the mrpack", result.Paths)
	}
	if !strings.HasSuffix(result.Paths[0], ".zip") || !strings.HasSuffix(result.Paths[1], ".mrpack") {
		t.Errorf("paths = %v", result.Paths)
	}
	for _, path := range result.Paths {
		if _, err := os.Stat(path); err != nil {
			t.Errorf("missing %s: %v", path, err)
		}
	}
	if !contains(entries(t, result.Paths[1]), "modrinth.index.json") {
		t.Errorf("the mrpack has no index")
	}
}

// covers both formats refusing an mrpack without a loader version
func TestBuildPackBothNeedsLoader(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	mods := packMods(t, folder)
	out := t.TempDir()
	if _, err := BuildPack(PackRequest{
		Name: "amigos", Game: "26.3",
		Format: PackBoth, Include: IncludeAll,
		Folder: folder, OutDir: out, Mods: mods,
	}); err == nil {
		t.Fatal("BuildPack() accepted both without a loader version")
	}
	left, _ := filepath.Glob(filepath.Join(out, "amigos.*"))
	if len(left) != 0 {
		t.Errorf("a failed both left files behind: %v", left)
	}
}

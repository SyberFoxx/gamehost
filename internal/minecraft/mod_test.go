package minecraft

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// writeJar creates a jar holding one fabric.mod.json plus a filler entry.
func writeJar(t *testing.T, dir, name, manifest string) string {
	t.Helper()

	path := filepath.Join(dir, name)
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	writer := zip.NewWriter(file)
	if manifest != "" {
		entry, err := writer.Create("fabric.mod.json")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte(manifest)); err != nil {
			t.Fatal(err)
		}
	}
	filler, err := writer.Create("assets/readme.txt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := filler.Write([]byte("filler")); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

const clientManifest = `{
  "schemaVersion": 1,
  "id": "sodium",
  "name": "Sodium",
  "version": "0.6.0",
  "environment": "client",
  "depends": {"minecraft": "~26.3", "fabricloader": ">=0.16"}
}`

const serverManifest = `{
  "schemaVersion": 1,
  "id": "lithium",
  "name": "Lithium",
  "version": "0.15.0",
  "environment": "server",
  "depends": {"minecraft": "26.3", "java": ">=21"}
}`

const wildcardManifest = `{
  "schemaVersion": 1,
  "id": "iris",
  "name": "Iris",
  "version": "1.8.0",
  "environment": "*",
  "entrypoints": {"client": ["net.iris.Main"]},
  "depends": {"minecraft": "*", "fabric-api": "*"}
}`

// covers a folder holding a client mod, a server mod, an inferred client mod,
// a jar that is not a mod and a file that only looks like one
func TestScanDir(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "sodium.jar", clientManifest)
	writeJar(t, dir, "lithium.jar", serverManifest)
	writeJar(t, dir, "iris.jar", wildcardManifest)
	writeJar(t, dir, "random.jar", "")
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("hola"), 0o644); err != nil {
		t.Fatal(err)
	}

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	if len(mods) != 4 {
		t.Fatalf("mods = %d, want 4 jars", len(mods))
	}

	byID := map[string]Mod{}
	for _, mod := range mods {
		byID[mod.ID] = mod
	}

	if side, verified := byID["sodium"].Sides(); side != SideClient || !verified {
		t.Errorf("sodium = %s verified=%v, want client", side, verified)
	}
	if side, _ := byID["lithium"].Sides(); side != SideServer {
		t.Errorf("lithium = %s, want server", side)
	}
	if side, verified := byID["iris"].Sides(); side != SideClient || verified {
		t.Errorf("iris = %s verified=%v, want an inferred client mod", side, verified)
	}
	if byID[""].Problem == "" {
		t.Error("the jar without fabric.mod.json was not reported")
	}
}

// covers a mod checked against the server it is meant for
func TestModCheck(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := writeJar(t, dir, "sodium.jar", clientManifest)
	mod, err := ReadMod(path)
	if err != nil {
		t.Fatalf("ReadMod() error = %v", err)
	}

	ok := mod.Check(Target{Game: "26.3", Loader: "0.20.1", Java: 25})
	if len(ok) != 0 {
		t.Fatalf("issues = %v, want none", ok)
	}

	bad := mod.Check(Target{Game: "1.21.1", Loader: "0.15.0", Java: 17})
	if len(bad) != 2 {
		t.Fatalf("issues = %d, want the game and the loader: %v", len(bad), bad)
	}
	for _, issue := range bad {
		if !issue.Fatal {
			t.Errorf("%s issue is not fatal: %s", issue.Field, issue.Text)
		}
	}
}

// covers a mod that says nothing about the game version
func TestModCheckUnstatedGame(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	path := writeJar(t, dir, "mystery.jar", `{"id": "mystery", "version": "1.0"}`)
	mod, err := ReadMod(path)
	if err != nil {
		t.Fatalf("ReadMod() error = %v", err)
	}

	issues := mod.Check(Target{Game: "26.3"})
	if len(issues) != 1 {
		t.Fatalf("issues = %v", issues)
	}
	if issues[0].Fatal {
		t.Error("an unstated version is a warning, not a blocker")
	}
	if !strings.Contains(issues[0].Text, "cannot confirm") {
		t.Errorf("text = %q", issues[0].Text)
	}
}

// covers dependencies nobody provides and the ones the loader owns
func TestMissing(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "iris.jar", wildcardManifest)
	writeJar(t, dir, "lithium.jar", serverManifest)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	missing := Missing(mods)
	if got := missing["iris"]; !slices.Equal(got, []string{"fabric-api"}) {
		t.Errorf("missing for iris = %v, want fabric-api only", got)
	}
	if len(missing["lithium"]) != 0 {
		t.Errorf("lithium reports missing %v", missing["lithium"])
	}
}

// covers the same mod installed twice
func TestDuplicates(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "lithium-1.jar", serverManifest)
	writeJar(t, dir, "lithium-2.jar", serverManifest)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	dupes := Duplicates(mods)
	if len(dupes["lithium"]) != 2 {
		t.Fatalf("duplicates = %v", dupes)
	}
}

// covers a Fabric API module collapsing into the single jar to install
func TestMissingCollapsesFabricModules(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "sodium.jar", `{
		"id": "sodium", "version": "0.9.4",
		"depends": {"minecraft": "*", "fabric-rendering-fluids-v1": "*"}
	}`)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	if got := Missing(mods)["sodium"]; !slices.Equal(got, []string{"fabric-api"}) {
		t.Errorf("missing = %v, want fabric-api", got)
	}
}

// covers provides answering for a module, in both shapes the format allows
func TestMissingHonoursProvides(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "sodium.jar", `{
		"id": "sodium", "version": "0.9.4",
		"depends": {"fabric-rendering-fluids-v1": "*", "custom-lib": "*"}
	}`)
	writeJar(t, dir, "bundle.jar", `{
		"id": "bundle", "version": "1.0",
		"provides": ["fabric-rendering-fluids-v1", {"id": "custom-lib", "version": "2.0"}]
	}`)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	if got := Missing(mods)["sodium"]; len(got) != 0 {
		t.Errorf("missing = %v, want none", got)
	}
}

// covers MixinExtras coming with the loader
func TestMissingKnowsLoaderBundles(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "lithium.jar", `{
		"id": "lithium", "version": "0.26.4",
		"depends": {"mixinextras": ">=0.5", "minecraft": "26.3"}
	}`)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	if got := Missing(mods)["lithium"]; len(got) != 0 {
		t.Errorf("missing = %v, want none: the loader bundles MixinExtras", got)
	}
}

// covers the curated side winning over what the manifest claims
func TestIdentifyPicksRemoteSide(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "sodium.jar", `{"id": "sodium", "name": "Sodium", "environment": "*"}`)
	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}

	hash := mods[0].SHA512
	if hash == "" {
		t.Fatal("ScanDir did not hash the jar")
	}

	index := Modrinth{
		Get: func(_ context.Context, _ string) ([]byte, error) {
			return []byte(`[{"id":"AANobbMI","slug":"sodium","title":"Sodium","client_side":"required","server_side":"unsupported"}]`), nil
		},
		Post: func(_ context.Context, _ string, _ []byte) ([]byte, error) {
			return []byte(`{"` + hash + `":{"project_id":"AANobbMI"}}`), nil
		},
	}

	matched, err := Identify(context.Background(), mods, index)
	if err != nil {
		t.Fatalf("Identify() error = %v", err)
	}
	if matched != 1 {
		t.Fatalf("matched = %d", matched)
	}
	if side, verified := mods[0].Sides(); side != SideClient || !verified {
		t.Errorf("side = %s verified=%v, want client from Modrinth", side, verified)
	}
	if mods[0].Source() != "modrinth" {
		t.Errorf("source = %q", mods[0].Source())
	}
}

// covers the lookup staying offline when the API is unreachable
func TestIdentifyFailureKeepsJarSides(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "lithium.jar", serverManifest)
	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}

	index := Modrinth{
		Get:  func(context.Context, string) ([]byte, error) { return nil, errors.New("offline") },
		Post: func(context.Context, string, []byte) ([]byte, error) { return nil, errors.New("offline") },
	}
	if _, err := Identify(context.Background(), mods, index); err == nil {
		t.Fatal("Identify() hid the failure")
	}
	if side, _ := mods[0].Sides(); side != SideServer {
		t.Errorf("side = %s, want the jar answer to survive", side)
	}
}

// nestedJar builds an in-memory jar holding one fabric.mod.json.
func nestedJar(t *testing.T, manifest string) []byte {
	t.Helper()

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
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
	return buffer.Bytes()
}

// writeBundle writes a jar whose manifest declares nested module jars.
func writeBundle(t *testing.T, dir, name, manifest string, nested map[string][]byte) {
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
	for path, body := range nested {
		inner, err := writer.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := inner.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

// covers a bundle answering for the modules it ships inside
func TestMissingReadsNestedModules(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJar(t, dir, "sodium.jar", `{
		"id": "sodium", "version": "0.9.4",
		"depends": {"fabric-rendering-fluids-v1": "*"}
	}`)
	writeBundle(t, dir, "fabric-api.jar", `{
		"id": "fabric-api", "version": "0.169.0",
		"jars": [{"file": "META-INF/jars/mod.jar"}]
	}`, map[string][]byte{
		"META-INF/jars/mod.jar": nestedJar(t, `{"id": "fabric-rendering-fluids-v1"}`),
	})

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	if got := Missing(mods)["sodium"]; len(got) != 0 {
		t.Errorf("missing = %v, want none: the bundle ships that module", got)
	}
}

// covers a fabric.mod.json whose ranges are arrays
func TestDecodeModArrayRanges(t *testing.T) {
	t.Parallel()

	body := []byte(`{
		"schemaVersion": 1,
		"id": "jei",
		"version": "15.75.0",
		"environment": "both",
		"depends": {"minecraft": "1.20.1", "fabric-api": ["<0.90", ">=0.92"]},
		"breaks": {"mezz_config_gui": ["<0.7.1"]}
	}`)
	mod, err := DecodeMod(body)
	if err != nil {
		t.Fatalf("DecodeMod() error = %v", err)
	}
	if got := mod.Depends["fabric-api"]; got != "<0.90 || >=0.92" {
		t.Errorf("fabric-api range = %q", got)
	}
	if got := mod.Breaks["mezz_config_gui"]; got != "<0.7.1" {
		t.Errorf("breaks range = %q", got)
	}
	if issues := mod.Check(Target{Game: "1.20.1"}); len(issues) != 0 {
		t.Errorf("issues = %v", issues)
	}
}

// covers the alternatives an array range joins
func TestSatisfiesAlternatives(t *testing.T) {
	t.Parallel()

	cases := []struct {
		predicate string
		version   string
		want      bool
	}{
		{">=1.0 || <0.5", "1.2", true},
		{">=1.0 || <0.5", "0.4", true},
		{">=1.0 || <0.5", "0.7", false},
		{">=0.92 || <0.90", "0.95", true},
	}
	for _, c := range cases {
		if got := satisfies(c.predicate, c.version); got != c.want {
			t.Errorf("satisfies(%q, %q) = %v, want %v", c.predicate, c.version, got, c.want)
		}
	}
}

// covers a standalone jar-in-jar wrapper, the shape MezzConfig ships
func TestReadModJarJarWrapper(t *testing.T) {
	t.Parallel()

	inner := jarBytes(t, map[string][]byte{"META-INF/mods.toml": []byte(`modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="mezz_config"
version="0.7.1"
[[dependencies.mezz_config]]
    modId="minecraft"
    mandatory=true
    versionRange="[1.20.1]"
`)})
	dir := t.TempDir()
	writeJarBytes(t, dir, "mezz_config-standalone.jar", map[string][]byte{
		"META-INF/jarjar/mezz_config-0.7.1.jar": inner,
	})

	mod, err := ReadMod(filepath.Join(dir, "mezz_config-standalone.jar"))
	if err != nil {
		t.Fatalf("ReadMod() error = %v", err)
	}
	if mod.ID != "mezz_config" || mod.Version != "0.7.1" || mod.Loader != LoaderForge {
		t.Errorf("mod = %+v", mod)
	}
	if issues := mod.Check(Target{Game: "1.20.1", Kind: LoaderForge}); len(issues) != 0 {
		t.Errorf("issues = %v", issues)
	}
}

// covers the manifest and index spellings of the same version
func TestSameVersion(t *testing.T) {
	t.Parallel()

	cases := []struct {
		left, right string
		want        bool
	}{
		{"9.2.14", "9.2.14+fabric", true},
		{"1.20.1-85-FABRIC", "1.20.1-85-fabric", true},
		{"0.92.13+1.20.1", "0.92.13+1.20.1", true},
		{"15.56.0.205", "15.56.0.205", true},
		{"9.2.14", "9.3.1+fabric", false},
	}
	for _, c := range cases {
		if got := sameVersion(c.left, c.right); got != c.want {
			t.Errorf("sameVersion(%q, %q) = %v, want %v", c.left, c.right, got, c.want)
		}
	}
}

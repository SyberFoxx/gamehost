package minecraft

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// zipWriter starts a zip on one open file.
func zipWriter(file *os.File) *zip.Writer { return zip.NewWriter(file) }

const forgeToml = `modLoader="javafml"
loaderVersion="[51,)"
license="MIT"

[[mods]]
modId="jei"
version="19.76.1.484"
displayName="Just Enough Items"

[[dependencies.jei]]
    modId="mezz_config"
    mandatory=true
    versionRange="[0.6.10,1.0.0)"
    ordering="AFTER"
    side="BOTH"

[[dependencies.jei]]
    modId="mezz_config_gui"
    mandatory=false
    versionRange="[0.7.1,0.8)"
    ordering="AFTER"
    side="CLIENT"

[[dependencies.jei]]
    modId="minecraft"
    mandatory=true
    versionRange="[1.21, 1.21.1)"
`

const neoForgeToml = `modLoader="javafml"
loaderVersion="[4,)"

[[mods]]
modId="jei"
version="31.24.0.132"
displayName="Just Enough Items"

[[dependencies.jei]]
    modId="mezz_config"
    type="required"
    versionRange="[0.6.10,1.0.0)"
    side="BOTH"

[[dependencies.jei]]
    modId="mezz_config_gui"
    type="optional"
    versionRange="[0.6.6,0.7)"
    side="CLIENT"

[[dependencies.jei]]
    modId="neoforge"
    type="required"
    versionRange="[26.3.0.1-beta,)"

[[dependencies.jei]]
    modId="minecraft"
    type="required"
    versionRange="[26.3]"
`

// writeTomlJar creates a jar holding one TOML manifest.
func writeTomlJar(t *testing.T, dir, name, path, body string) {
	t.Helper()

	file, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()

	writer := zipWriter(file)
	entry, err := writer.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write([]byte(body)); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
}

// covers a Forge manifest: required dependencies only, optional dropped
func TestDecodeForgeToml(t *testing.T) {
	t.Parallel()

	mod, err := decodeModsToml([]byte(forgeToml), LoaderForge)
	if err != nil {
		t.Fatalf("decodeModsToml() error = %v", err)
	}
	if mod.ID != "jei" || mod.Name != "Just Enough Items" || mod.Version != "19.76.1.484" {
		t.Errorf("mod = %+v", mod)
	}
	if mod.Loader != LoaderForge {
		t.Errorf("loader = %q", mod.Loader)
	}
	if _, ok := mod.Depends["mezz_config_gui"]; ok {
		t.Error("an optional dependency was kept as required")
	}
	for _, want := range []string{"mezz_config", "minecraft"} {
		if _, ok := mod.Depends[want]; !ok {
			t.Errorf("missing required dependency %q", want)
		}
	}
	if side, verified := mod.Sides(); side != SideUnknown || verified {
		t.Errorf("side = %s verified=%v; a TOML manifest declares no side", side, verified)
	}
}

// covers a NeoForge manifest, where type says required
func TestDecodeNeoForgeToml(t *testing.T) {
	t.Parallel()

	mod, err := decodeModsToml([]byte(neoForgeToml), LoaderNeoForge)
	if err != nil {
		t.Fatalf("decodeModsToml() error = %v", err)
	}
	if _, ok := mod.Depends["mezz_config_gui"]; ok {
		t.Error("an optional dependency was kept as required")
	}
	if got := mod.Depends["neoforge"]; got != "[26.3.0.1-beta,)" {
		t.Errorf("neoforge range = %q", got)
	}
}

// covers the Maven ranges Forge mods use
func TestSatisfiesRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		versionRange string
		version      string
		want         bool
	}{
		{"[1.21, 1.21.1)", "1.21", true},
		{"[1.21, 1.21.1)", "1.21.1", false},
		{"[26.3]", "26.3", true},
		{"[26.3]", "26.4", false},
		{"[51.0.31,)", "66.1.9", true},
		{"[26.3.0.1-beta,)", "26.3.0.119", true},
		{"(,1.21]", "1.20.4", true},
		{"(,1.21]", "1.22", false},
		{"*", "26.3", true},
		{"1.20.x", "1.20.4", true},
	}
	for _, tt := range tests {
		if got := satisfiesRange(tt.versionRange, tt.version); got != tt.want {
			t.Errorf("satisfiesRange(%q, %q) = %v, want %v", tt.versionRange, tt.version, got, tt.want)
		}
	}
}

// covers a jar being recognised by the manifest its loader reads
func TestReadModDetectsLoader(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeTomlJar(t, dir, "forge.jar", "META-INF/mods.toml", forgeToml)
	writeTomlJar(t, dir, "neo.jar", "META-INF/neoforge.mods.toml", neoForgeToml)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	if len(mods) != 2 {
		t.Fatalf("mods = %d, want 2", len(mods))
	}
	loaders := map[string]string{}
	for _, mod := range mods {
		loaders[mod.File] = mod.Loader
	}
	if loaders["forge.jar"] != LoaderForge {
		t.Errorf("forge.jar = %q", loaders["forge.jar"])
	}
	if loaders["neo.jar"] != LoaderNeoForge {
		t.Errorf("neo.jar = %q", loaders["neo.jar"])
	}
}

// covers a Forge mod checked against the game and the loader it names
func TestCheckModsToml(t *testing.T) {
	t.Parallel()

	mod, err := decodeModsToml([]byte(forgeToml), LoaderForge)
	if err != nil {
		t.Fatal(err)
	}

	ok := mod.Check(Target{Game: "1.21"})
	if len(ok) != 0 {
		t.Fatalf("issues = %v, want none", ok)
	}

	// The upper bound of a Forge range often sits just under the version it
	// targets, so a mismatch inside 1.21 is a warning.
	edge := mod.Check(Target{Game: "1.21.1"})
	if len(edge) != 1 || edge[0].Fatal {
		t.Fatalf("issues = %v, want a non-fatal boundary warning", edge)
	}

	far := mod.Check(Target{Game: "26.3"})
	if len(far) != 1 || !far[0].Fatal {
		t.Fatalf("issues = %v, want a blocker for another family", far)
	}
	if !strings.Contains(far[0].Text, "1.21") {
		t.Errorf("text = %q", far[0].Text)
	}
}

// covers a NeoForge mod whose loader range the server does not satisfy
func TestCheckNeoForgeLoaderRange(t *testing.T) {
	t.Parallel()

	mod, err := decodeModsToml([]byte(neoForgeToml), LoaderNeoForge)
	if err != nil {
		t.Fatal(err)
	}

	issues := mod.Check(Target{Game: "26.3", Loader: "21.1.268"})
	if len(issues) != 1 || issues[0].Field != "neoforge" {
		t.Fatalf("issues = %v, want the loader mismatch", issues)
	}
}

// covers a required mod dependency nobody provides
func TestMissingModsToml(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeTomlJar(t, dir, "jei.jar", "META-INF/mods.toml", forgeToml)

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatalf("ScanDir() error = %v", err)
	}
	missing := Missing(mods)
	if got := missing["jei"]; len(got) != 1 || got[0] != "mezz_config" {
		t.Errorf("missing = %v, want mezz_config", got)
	}
}

// covers a jar built for another loader: it is a blocker, not compatible
func TestCheckWrongLoader(t *testing.T) {
	t.Parallel()

	mod, err := decodeModsToml([]byte(forgeToml), LoaderForge)
	if err != nil {
		t.Fatal(err)
	}

	issues := mod.Check(Target{Game: "1.21", Kind: LoaderNeoForge})
	if len(issues) != 1 || !issues[0].Fatal || issues[0].Field != "loader" {
		t.Fatalf("issues = %v, want one fatal loader issue", issues)
	}
	if !strings.Contains(issues[0].Text, "Forge") || !strings.Contains(issues[0].Text, "NeoForge") {
		t.Errorf("text = %q, want it to name both loaders", issues[0].Text)
	}

	if got := mod.Check(Target{Game: "1.21", Kind: LoaderForge}); len(got) != 0 {
		t.Errorf("issues = %v, want none when the loader matches", got)
	}
	if got := mod.Check(Target{Game: "1.21"}); len(got) != 0 {
		t.Errorf("issues = %v, want none when the target names no loader", got)
	}
}

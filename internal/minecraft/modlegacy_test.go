package minecraft

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// jarBytes builds one jar in memory.
func jarBytes(t *testing.T, entries map[string][]byte) []byte {
	t.Helper()

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for name, body := range entries {
		entry, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	return buffer.Bytes()
}

// writeJarBytes writes one jar built from entries.
func writeJarBytes(t *testing.T, dir, name string, entries map[string][]byte) string {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, jarBytes(t, entries), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const legacyInfo = `[{
	"modid": "oldmod",
	"name": "Old Mod",
	"version": "1.4.2",
	"mcversion": "1.12.2",
	"requiredMods": ["forge@[14.23,)", "codechickenlib@[3.2,)"]
}]`

// covers the metadata Forge read before 1.13
func TestDecodeMcmodInfo(t *testing.T) {
	t.Parallel()

	mod, err := decodeMcmodInfo([]byte(legacyInfo))
	if err != nil {
		t.Fatalf("decodeMcmodInfo() error = %v", err)
	}
	if mod.ID != "oldmod" || mod.Name != "Old Mod" || mod.Version != "1.4.2" || mod.Loader != LoaderForge {
		t.Errorf("mod = %+v", mod)
	}
	if got := mod.Depends["minecraft"]; got != "1.12.2" {
		t.Errorf("minecraft = %q", got)
	}
	if got := mod.Depends["codechickenlib"]; got != "[3.2,)" {
		t.Errorf("codechickenlib range = %q", got)
	}

	ok := mod.Check(Target{Game: "1.12.2"})
	if len(ok) != 0 {
		t.Errorf("issues = %v, want none on 1.12.2", ok)
	}
	bad := mod.Check(Target{Game: "26.3"})
	if len(bad) != 1 || !bad[0].Fatal {
		t.Errorf("issues = %v, want a blocker on another game", bad)
	}

	// The object form wraps the list in modList.
	wrapped := `{"modList": ` + legacyInfo + `}`
	if again, err := decodeMcmodInfo([]byte(wrapped)); err != nil || again.ID != "oldmod" {
		t.Errorf("modList form = %+v, %v", again, err)
	}
}

// covers a 1.12.2 jar being found by the scan
func TestScanFindsMcmodInfo(t *testing.T) {
	t.Parallel()

	dir := t.TempDir()
	writeJarBytes(t, dir, "old.jar", map[string][]byte{"mcmod.info": []byte(legacyInfo)})

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 || mods[0].Loader != LoaderForge || mods[0].ID != "oldmod" {
		t.Fatalf("mods = %+v", mods)
	}
	// FML and Forge are provided by the loader, not missing.
	missing := Missing(mods)
	if got := missing["oldmod"]; len(got) != 1 || got[0] != "codechickenlib" {
		t.Errorf("missing = %v, want codechickenlib", got)
	}
}

// covers a Forge or NeoForge mod carrying a dependency under META-INF/jarjar
func TestReadJarJarProvides(t *testing.T) {
	t.Parallel()

	inner := jarBytes(t, map[string][]byte{
		"META-INF/mods.toml": []byte(`modLoader="javafml"
loaderVersion="[51,)"
[[mods]]
modId="geckolib"
version="4.0.0"
[[dependencies.geckolib]]
    modId="minecraft"
    mandatory=true
    versionRange="[26.3]"
`),
	})
	outerToml := `modLoader="javafml"
loaderVersion="[51,)"
[[mods]]
modId="outer"
version="1.0.0"
[[dependencies.outer]]
    modId="geckolib"
    mandatory=true
    versionRange="[4.0,)"
[[dependencies.outer]]
    modId="minecraft"
    mandatory=true
    versionRange="[26.3]"
`
	dir := t.TempDir()
	writeJarBytes(t, dir, "outer.jar", map[string][]byte{
		"META-INF/mods.toml":           []byte(outerToml),
		"META-INF/jarjar/geckolib.jar": inner,
	})

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 1 {
		t.Fatalf("mods = %d", len(mods))
	}
	if !strings.Contains(strings.Join(mods[0].Nested, ","), "geckolib") {
		t.Errorf("nested = %v, want geckolib", mods[0].Nested)
	}
	if got := Missing(mods); len(got) != 0 {
		t.Errorf("missing = %v, want none: the jar carries its dependency", got)
	}
	if issues := mods[0].Check(Target{Game: "26.3", Kind: LoaderForge}); len(issues) != 0 {
		t.Errorf("issues = %v", issues)
	}
}

// covers a Forge mod whose Java requirement the server does not meet
func TestCheckModsTomlJava(t *testing.T) {
	t.Parallel()

	body := `modLoader="javafml"
loaderVersion="[51,)"
[[mods]]
modId="demomod"
version="1.0.0"
[[dependencies.demomod]]
    modId="minecraft"
    mandatory=true
    versionRange="[26.3]"
[[dependencies.demomod]]
    modId="java"
    mandatory=true
    versionRange="[21,)"
`
	mod, err := decodeModsToml([]byte(body), LoaderForge)
	if err != nil {
		t.Fatal(err)
	}

	bad := mod.Check(Target{Game: "26.3", Java: 17})
	if len(bad) != 1 || bad[0].Field != "java" || !bad[0].Fatal {
		t.Fatalf("issues = %v, want one Java blocker", bad)
	}
	ok := mod.Check(Target{Game: "26.3", Java: 25})
	if len(ok) != 0 {
		t.Errorf("issues = %v, want none on Java 25", ok)
	}
}

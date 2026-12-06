package corekeeper

import (
	"archive/zip"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// testInstance keeps only what the mods manager reads.
func testInstance(t *testing.T) instance.Instance {
	t.Helper()
	return instance.Instance{InstallDir: t.TempDir()}
}

// writeModZip writes one zip with the given entries.
func writeModZip(t *testing.T, path string, entries map[string]string) {
	t.Helper()

	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	writer := zip.NewWriter(file)
	for name, body := range entries {
		out, err := writer.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(out, body); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// covers the mods path the loader scans
func TestModsPath(t *testing.T) {
	inst := instance.Instance{InstallDir: "/srv/ck"}
	want := "/srv/ck/CoreKeeperServer_Data/StreamingAssets/Mods"
	if got := ModsPath(inst); got != want {
		t.Fatalf("ModsPath() = %q, want %q", got, want)
	}
}

// covers installing a zip whose manifest is at its root
func TestInstallModFromZip(t *testing.T) {
	inst := testInstance(t)
	zipPath := filepath.Join(t.TempDir(), "core-lib.zip")
	writeModZip(t, zipPath, map[string]string{
		"ModManifest.json": `{"name":"CoreLib","version":"1.2.3"}`,
		"CoreLib.dll":      "binary",
		"config/main.json": "{}",
	})

	result, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if result.File != "CoreLib" || result.Name != "CoreLib" || result.Version != "1.2.3" {
		t.Fatalf("InstallMod() = %+v", result)
	}
	if len(result.Replaced) != 0 {
		t.Errorf("Replaced = %v", result.Replaced)
	}
	if !strings.Contains(result.Note, "client-only") || !strings.Contains(result.Note, "same mods") {
		t.Errorf("Note = %q", result.Note)
	}
	for _, want := range []string{"CoreLib.dll", "config/main.json"} {
		if _, err := os.Stat(filepath.Join(ModsPath(inst), "CoreLib", filepath.FromSlash(want))); err != nil {
			t.Errorf("installed mod is missing %s: %v", want, err)
		}
	}
}

// covers a zip that wraps the mod in one top-level folder
func TestInstallModFromZipRootFolder(t *testing.T) {
	inst := testInstance(t)
	zipPath := filepath.Join(t.TempDir(), "qol.zip")
	writeModZip(t, zipPath, map[string]string{
		"Core Keeper QoL/ModManifest.json": `{"name":"Core Keeper QoL","version":"1.0.0"}`,
		"Core Keeper QoL/QoL.dll":          "binary",
	})

	result, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if result.File != "Core-Keeper-QoL" {
		t.Errorf("File = %q", result.File)
	}
	if _, err := os.Stat(filepath.Join(ModsPath(inst), "Core-Keeper-QoL", "QoL.dll")); err != nil {
		t.Errorf("installed mod is missing its dll: %v", err)
	}
}

// covers installing a folder and replacing an earlier install in one step
func TestInstallModFromFolderAndReplace(t *testing.T) {
	inst := testInstance(t)
	source := filepath.Join(t.TempDir(), "corelib")
	if err := os.MkdirAll(source, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, ManifestFile), []byte(`{"name":"CoreLib","version":"1.0.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(source, "old.dll"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := (Runner{}).InstallMod(context.Background(), inst, source, ""); err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}

	// The next install drops the old jar: the replacement is complete.
	zipPath := filepath.Join(t.TempDir(), "corelib.zip")
	writeModZip(t, zipPath, map[string]string{
		"ModManifest.json": `{"name":"CoreLib","version":"2.0.0"}`,
		"new.dll":          "new",
	})
	result, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, "")
	if err != nil {
		t.Fatalf("replace error = %v", err)
	}
	if len(result.Replaced) != 1 || result.Replaced[0] != "CoreLib" {
		t.Errorf("Replaced = %v", result.Replaced)
	}
	if _, err := os.Stat(filepath.Join(ModsPath(inst), "CoreLib", "old.dll")); !os.IsNotExist(err) {
		t.Errorf("old.dll survived the replacement: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ModsPath(inst), "CoreLib", "new.dll")); err != nil {
		t.Errorf("new.dll missing: %v", err)
	}
}

// covers replacing a manual install that used another folder name
func TestInstallModReplacesSameNameFolder(t *testing.T) {
	inst := testInstance(t)
	manual := filepath.Join(ModsPath(inst), "corelib")
	if err := os.MkdirAll(manual, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manual, ManifestFile), []byte(`{"name":"CoreLib","version":"0.9.0"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(manual, "old.dll"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}

	zipPath := filepath.Join(t.TempDir(), "corelib.zip")
	writeModZip(t, zipPath, map[string]string{
		"ModManifest.json": `{"name":"CoreLib","version":"1.0.0"}`,
		"new.dll":          "new",
	})
	result, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if len(result.Replaced) != 1 || result.Replaced[0] != "corelib" {
		t.Errorf("Replaced = %v", result.Replaced)
	}
	if _, err := os.Stat(manual); !os.IsNotExist(err) {
		t.Errorf("the manual folder survived: %v", err)
	}
	if _, err := os.Stat(filepath.Join(ModsPath(inst), "CoreLib", "old.dll")); !os.IsNotExist(err) {
		t.Errorf("the old content survived: %v", err)
	}
	entries, err := os.ReadDir(ModsPath(inst))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the mods folder has %d entries, want one", len(entries))
	}
}

// covers the refusal of a zip entry that escapes the mod folder
func TestInstallModRejectsEscapingEntry(t *testing.T) {
	inst := testInstance(t)
	zipPath := filepath.Join(t.TempDir(), "evil.zip")
	writeModZip(t, zipPath, map[string]string{
		"ModManifest.json": `{"name":"Evil","version":"1.0.0"}`,
		"../evil.txt":      "escaped",
	})

	if _, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, ""); err == nil {
		t.Fatal("InstallMod() accepted an escaping entry")
	}
	if _, err := os.Stat(filepath.Join(ModsPath(inst), "Evil")); !os.IsNotExist(err) {
		t.Errorf("a failed install left a mod folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(inst.InstallDir, "CoreKeeperServer_Data", "evil.txt")); !os.IsNotExist(err) {
		t.Errorf("an entry escaped the mods folder: %v", err)
	}
}

// covers the previous install surviving a failed replacement
func TestInstallModKeepsPreviousOnFailure(t *testing.T) {
	inst := testInstance(t)
	good := filepath.Join(t.TempDir(), "good.zip")
	writeModZip(t, good, map[string]string{
		"ModManifest.json": `{"name":"CoreLib","version":"1.0.0"}`,
		"good.dll":         "good",
	})
	if _, err := (Runner{}).InstallMod(context.Background(), inst, good, ""); err != nil {
		t.Fatal(err)
	}

	bad := filepath.Join(t.TempDir(), "bad.zip")
	writeModZip(t, bad, map[string]string{
		"ModManifest.json": `{"name":"CoreLib","version":"2.0.0"}`,
		"../escape.txt":    "bad",
	})
	if _, err := (Runner{}).InstallMod(context.Background(), inst, bad, ""); err == nil {
		t.Fatal("InstallMod() accepted a bad replacement")
	}

	manifest, err := ReadManifest(filepath.Join(ModsPath(inst), "CoreLib"))
	if err != nil {
		t.Fatalf("the previous install disappeared: %v", err)
	}
	if manifest.Version != "1.0.0" {
		t.Errorf("previous version = %q", manifest.Version)
	}
	if _, err := os.Stat(filepath.Join(ModsPath(inst), "CoreLib", "good.dll")); err != nil {
		t.Errorf("previous file disappeared: %v", err)
	}
}

// covers the zips a person can hand it by mistake
func TestInstallModRejectsBadZip(t *testing.T) {
	inst := testInstance(t)
	tests := []struct {
		name    string
		entries map[string]string
		want    string
	}{
		{"no manifest", map[string]string{"CoreLib.dll": "x"}, "no ModManifest.json"},
		{"two manifests", map[string]string{
			"a/ModManifest.json": `{"name":"A"}`,
			"b/ModManifest.json": `{"name":"B"}`,
		}, "more than one"},
		{"too deep", map[string]string{"a/b/ModManifest.json": `{"name":"A"}`}, "too deep"},
		{"nameless", map[string]string{"ModManifest.json": `{"version":"1.0.0"}`}, "has no name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			zipPath := filepath.Join(t.TempDir(), "mod.zip")
			writeModZip(t, zipPath, tt.entries)
			_, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, "")
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("InstallMod() error = %v, want %q", err, tt.want)
			}
		})
	}

	// A file that is neither a folder nor a .zip is refused with its name.
	plain := filepath.Join(t.TempDir(), "mod.txt")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Runner{}).InstallMod(context.Background(), inst, plain, ""); err == nil ||
		!strings.Contains(err.Error(), "neither a folder nor a .zip") {
		t.Errorf("InstallMod() error = %v", err)
	}
}

// covers the version refusal and the empty reference
func TestInstallModRefusesVersion(t *testing.T) {
	inst := testInstance(t)
	zipPath := filepath.Join(t.TempDir(), "mod.zip")
	writeModZip(t, zipPath, map[string]string{"ModManifest.json": `{"name":"A","version":"1"}`})

	_, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, "2")
	if err == nil || !strings.Contains(err.Error(), "--version") {
		t.Fatalf("InstallMod() error = %v", err)
	}
	_, err = (Runner{}).InstallMod(context.Background(), inst, "  ", "")
	if err == nil || !strings.Contains(err.Error(), "path") {
		t.Fatalf("InstallMod() error = %v", err)
	}
}

// covers listing an empty folder, a healthy mod and a broken one
func TestInstalledMods(t *testing.T) {
	inst := testInstance(t)
	files, err := (Runner{}).InstalledMods(context.Background(), inst, false)
	if err != nil || len(files) != 0 {
		t.Fatalf("InstalledMods() = %v, %v, want empty", files, err)
	}

	zipPath := filepath.Join(t.TempDir(), "mod.zip")
	writeModZip(t, zipPath, map[string]string{
		"ModManifest.json": `{"name":"CoreLib","version":"1.2.3"}`,
	})
	if _, err := (Runner{}).InstallMod(context.Background(), inst, zipPath, ""); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(ModsPath(inst), "Broken")
	if err := os.MkdirAll(broken, 0o755); err != nil {
		t.Fatal(err)
	}

	files, err = (Runner{}).InstalledMods(context.Background(), inst, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 {
		t.Fatalf("InstalledMods() = %+v", files)
	}
	byFile := map[string]string{}
	for _, file := range files {
		byFile[file.File] = file.Status
		if file.Side != "unknown" {
			t.Errorf("%s side = %q", file.File, file.Side)
		}
	}
	if byFile["CoreLib"] != "ok" {
		t.Errorf("CoreLib status = %q", byFile["CoreLib"])
	}
	if !strings.Contains(byFile["Broken"], "ModManifest.json") {
		t.Errorf("Broken status = %q", byFile["Broken"])
	}
}

// covers removing by name, by folder and the ambiguous and unknown cases
func TestRemoveMod(t *testing.T) {
	inst := testInstance(t)
	dir := ModsPath(inst)
	for folder, name := range map[string]string{"CoreLib": "CoreLib", "Same-a": "Same", "Same-b": "Same"} {
		if err := os.MkdirAll(filepath.Join(dir, folder), 0o755); err != nil {
			t.Fatal(err)
		}
		body := `{"name":"` + name + `","version":"1.0.0"}`
		if err := os.WriteFile(filepath.Join(dir, folder, ManifestFile), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := (Runner{}).RemoveMod(context.Background(), inst, "Same", false); err == nil ||
		!strings.Contains(err.Error(), "more than one") {
		t.Fatalf("ambiguous remove error = %v", err)
	}
	removed, err := (Runner{}).RemoveMod(context.Background(), inst, "corelib", false)
	if err != nil || removed != "CoreLib" {
		t.Fatalf("RemoveMod() = %q, %v", removed, err)
	}
	removed, err = (Runner{}).RemoveMod(context.Background(), inst, "Same-a", false)
	if err != nil || removed != "Same-a" {
		t.Fatalf("RemoveMod() = %q, %v", removed, err)
	}
	if _, err := (Runner{}).RemoveMod(context.Background(), inst, "Nope", false); err == nil ||
		!strings.Contains(err.Error(), "not a mod") {
		t.Fatalf("unknown remove error = %v", err)
	}
}

// covers the slug a manifest name turns into
func TestModSlug(t *testing.T) {
	tests := map[string]string{
		"CoreLib":         "CoreLib",
		"Core Keeper QoL": "Core-Keeper-QoL",
		" mod  name ":     "mod-name",
		"a/b":             "a-b",
		"日本":              "",
	}
	for name, want := range tests {
		if got := modSlug(name); got != want {
			t.Errorf("modSlug(%q) = %q, want %q", name, got, want)
		}
	}
}

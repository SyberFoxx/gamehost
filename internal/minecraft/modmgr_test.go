package minecraft

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// fakeModSource is an in-memory index and CDN for the manager tests.
type fakeModSource struct {
	releases   map[string]Release
	any        map[string]Release
	history    map[string][]ReleaseNote
	names      map[string]string
	bodies     map[string][]byte
	lookup     map[string]Remote
	choices    []Choice
	resolved   []string
	downloaded []string
}

func (f *fakeModSource) Search(context.Context, string, Filter, int) ([]Choice, error) {
	return f.choices, nil
}

func (f *fakeModSource) Release(_ context.Context, ref string, filter Filter) (Release, error) {
	f.resolved = append(f.resolved, ref)
	if filter.Any {
		if release, ok := f.any[ref]; ok {
			return release, nil
		}
	}
	release, ok := f.releases[ref]
	if !ok {
		return Release{}, ErrNoRelease
	}
	return release, nil
}

func (f *fakeModSource) ProjectName(_ context.Context, id string) (string, error) {
	if name, ok := f.names[id]; ok {
		return name, nil
	}
	return "", fmt.Errorf("no name for %s", id)
}

func (f *fakeModSource) History(_ context.Context, ref string, _ Filter) ([]ReleaseNote, error) {
	return f.history[ref], nil
}

func (f *fakeModSource) Download(_ context.Context, release Release, target string) error {
	f.downloaded = append(f.downloaded, release.File)
	body, ok := f.bodies[release.URL]
	if !ok {
		return os.ErrNotExist
	}
	return os.WriteFile(target, body, 0o644)
}

func (f *fakeModSource) Lookup(context.Context, []string) (map[string]Remote, error) {
	return f.lookup, nil
}

// forgeManifest is the metadata of a mod that only fits 1.20.1.
func forgeManifest(id, version string, deps ...string) []byte {
	var body strings.Builder
	body.WriteString("modLoader=\"javafml\"\nloaderVersion=\"[47,)\"\n[[mods]]\nmodId=\"" + id + "\"\nversion=\"" + version + "\"\n")
	body.WriteString("[[dependencies." + id + "]]\n    modId=\"minecraft\"\n    mandatory=true\n    versionRange=\"[1.20.1]\"\n")
	for _, dep := range deps {
		body.WriteString("[[dependencies." + id + "]]\n    modId=\"" + dep + "\"\n    mandatory=true\n    versionRange=\"[1,)\"\n")
	}
	return []byte(body.String())
}

// fabricManifest is the metadata of a Fabric mod with one side.
func fabricManifest(id, version, environment string) []byte {
	return []byte(`{"schemaVersion":1,"id":"` + id + `","version":"` + version +
		`","name":"` + id + `","environment":"` + environment + `","depends":{"minecraft":"1.20.1"}}`)
}

// modTestInstance builds a Minecraft instance on its own temp directory.
func modTestInstance(t *testing.T, publisher, game, loader string) instance.Instance {
	t.Helper()

	return instance.Instance{
		Name:    "srv",
		Game:    instance.GameMinecraft,
		DataDir: t.TempDir(),
		Minecraft: &instance.MinecraftSettings{
			Publisher:     publisher,
			Version:       game,
			LoaderVersion: loader,
		},
	}
}

// modFiles lists the jar names under an instance's mods folder.
func modFiles(t *testing.T, inst instance.Instance) []string {
	t.Helper()

	entries, err := os.ReadDir(filepath.Join(inst.DataDir, "mods"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names
}

// covers a mod installed with its required dependency
func TestInstallModWithDependency(t *testing.T) {
	t.Parallel()

	source := &fakeModSource{
		releases: map[string]Release{
			"jei": {
				Project: "P1", Slug: "jei", Name: "Just Enough Items", Version: "2.0.0",
				File: "jei-2.0.0.jar", URL: "https://cdn/jei.jar", Side: SideBoth,
				Dependencies: []Dependency{{ProjectID: "P2", Kind: DepRequired}},
			},
			"P2": {
				Project: "P2", Slug: "journeymap", Name: "JourneyMap", Version: "1.0.0",
				File: "journeymap-1.0.0.jar", URL: "https://cdn/jm.jar", Side: SideBoth,
			},
		},
		bodies: map[string][]byte{
			"https://cdn/jei.jar": jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "2.0.0")}),
			"https://cdn/jm.jar":  jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("journeymap", "1.0.0")}),
		},
	}
	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")

	result, err := Runner{Source: source}.InstallMod(context.Background(), inst, "jei", "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if result.File != "jei-2.0.0.jar" || result.Version != "2.0.0" {
		t.Errorf("result = %+v", result)
	}
	if len(result.Dependencies) != 1 || !strings.Contains(result.Dependencies[0], "JourneyMap") {
		t.Errorf("dependencies = %v", result.Dependencies)
	}
	files := modFiles(t, inst)
	if len(files) != 2 {
		t.Fatalf("files = %v, want the mod and its dependency", files)
	}
}

// covers a client-only project being refused before anything lands
func TestInstallModRefusesClientOnly(t *testing.T) {
	t.Parallel()

	source := &fakeModSource{releases: map[string]Release{
		"sodium": {Project: "P1", Name: "Sodium", Version: "1.0.0", File: "sodium.jar", URL: "https://cdn/sodium.jar", Side: SideClient},
	}}
	inst := modTestInstance(t, PublisherFabric, "1.20.1", "0.15.0")

	_, err := Runner{Source: source}.InstallMod(context.Background(), inst, "sodium", "")
	if err == nil || !strings.Contains(err.Error(), "client-only") {
		t.Fatalf("InstallMod() error = %v, want a client-only refusal", err)
	}
	if files := modFiles(t, inst); len(files) != 0 {
		t.Errorf("files = %v, want none", files)
	}
}

// covers replacing the previous jar of the same mod
func TestInstallModReplacesOldJar(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")
	dir := filepath.Join(inst.DataDir, "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJarBytes(t, dir, "jei-1.0.0.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0")})

	source := &fakeModSource{
		releases: map[string]Release{
			"jei": {Project: "P1", Name: "Just Enough Items", Version: "2.0.0", File: "jei-2.0.0.jar", URL: "https://cdn/jei.jar", Side: SideBoth},
		},
		bodies: map[string][]byte{"https://cdn/jei.jar": jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "2.0.0")})},
	}

	result, err := Runner{Source: source}.InstallMod(context.Background(), inst, "jei", "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if len(result.Replaced) != 1 || result.Replaced[0] != "jei-1.0.0.jar" {
		t.Errorf("replaced = %v", result.Replaced)
	}
	files := modFiles(t, inst)
	if len(files) != 1 || files[0] != "jei-2.0.0.jar" {
		t.Errorf("files = %v", files)
	}
}

// covers installing a jar the user already downloaded
func TestInstallModLocalJar(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")
	path := filepath.Join(t.TempDir(), "my-mod.jar")
	if err := os.WriteFile(path, jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("mymod", "1.0.0")}), 0o644); err != nil {
		t.Fatal(err)
	}

	result, err := Runner{}.InstallMod(context.Background(), inst, path, "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if result.File != "my-mod.jar" {
		t.Errorf("file = %q", result.File)
	}
	if len(result.Replaced) != 0 {
		t.Errorf("replaced = %v, want nothing: the staging jar is not a mod", result.Replaced)
	}
	if files := modFiles(t, inst); len(files) != 1 || files[0] != "my-mod.jar" {
		t.Errorf("files = %v", files)
	}
}

// covers a local client-only jar being refused
func TestInstallModLocalJarRefusesClientOnly(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherFabric, "1.20.1", "0.15.0")
	path := filepath.Join(t.TempDir(), "sodium.jar")
	if err := os.WriteFile(path, jarBytes(t, map[string][]byte{"fabric.mod.json": fabricManifest("sodium", "1.0.0", "client")}), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := Runner{}.InstallMod(context.Background(), inst, path, "")
	if err == nil || !strings.Contains(err.Error(), "client-only") {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if files := modFiles(t, inst); len(files) != 0 {
		t.Errorf("files = %v", files)
	}
}

// covers the status of an installed mod with a missing dependency
func TestInstalledModsReportsStatus(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")
	dir := filepath.Join(inst.DataDir, "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJarBytes(t, dir, "jei.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0", "absentmod")})
	writeJarBytes(t, dir, "sodium.jar", map[string][]byte{"fabric.mod.json": fabricManifest("sodium", "1.0.0", "both")})

	files, err := (Runner{}).InstalledMods(context.Background(), inst, true)
	if err != nil {
		t.Fatalf("InstalledMods() error = %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("files = %+v", files)
	}
	byFile := map[string]string{}
	for _, file := range files {
		byFile[file.File] = file.Status
	}
	if got := byFile["jei.jar"]; got != "missing: absentmod" {
		t.Errorf("jei status = %q", got)
	}
	if got := byFile["sodium.jar"]; !strings.Contains(got, "Fabric") {
		t.Errorf("sodium status = %q, want the loader mismatch", got)
	}
}

// covers removing by file name, by mod id and by slug
func TestRemoveMod(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")
	dir := filepath.Join(inst.DataDir, "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJarBytes(t, dir, "jei.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0")})

	removed, err := (Runner{}).RemoveMod(context.Background(), inst, "jei.jar", true)
	if err != nil || removed != "jei.jar" {
		t.Fatalf("RemoveMod(by file) = %q, %v", removed, err)
	}

	writeJarBytes(t, dir, "jei.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0")})
	removed, err = (Runner{}).RemoveMod(context.Background(), inst, "jei", true)
	if err != nil || removed != "jei.jar" {
		t.Fatalf("RemoveMod(by id) = %q, %v", removed, err)
	}

	writeJarBytes(t, dir, "jei.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0")})
	mods, err := ScanDir(dir)
	if err != nil || len(mods) != 1 {
		t.Fatalf("scan = %+v, %v", mods, err)
	}
	lookup := map[string]Remote{mods[0].SHA512: {Project: "P1", Slug: "just-enough-items"}}
	removed, err = (Runner{Source: &fakeModSource{lookup: lookup}}).RemoveMod(context.Background(), inst, "just-enough-items", false)
	if err != nil || removed != "jei.jar" {
		t.Fatalf("RemoveMod(by slug) = %q, %v", removed, err)
	}

	_, err = (Runner{}).RemoveMod(context.Background(), inst, "jei", true)
	if err == nil || !strings.Contains(err.Error(), "not installed") {
		t.Errorf("RemoveMod(missing) error = %v", err)
	}
}

// covers searching the index for this server
func TestFindMods(t *testing.T) {
	t.Parallel()

	source := &fakeModSource{choices: []Choice{{Slug: "jei", Title: "Just Enough Items", Side: SideBoth, Downloads: 12}}}
	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")

	choices, err := Runner{Source: source}.FindMods(context.Background(), inst, "jei", 5)
	if err != nil {
		t.Fatalf("FindMods() error = %v", err)
	}
	if len(choices) != 1 || choices[0].Slug != "jei" || choices[0].Downloads != 12 {
		t.Errorf("choices = %+v", choices)
	}
}

// covers a server without a mod loader
func TestModsNeedLoader(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherPaper, "1.20.1", "")
	_, err := (Runner{}).InstalledMods(context.Background(), inst, true)
	if err == nil || !strings.Contains(err.Error(), "fabric, forge or neoforge") {
		t.Fatalf("InstalledMods() error = %v", err)
	}
}

// covers a required dependency that only publishes a beta
func TestInstallModDependencyMayBeBeta(t *testing.T) {
	t.Parallel()

	source := &fakeModSource{
		releases: map[string]Release{
			"jei": {Project: "P1", Name: "JEI", Version: "1.0.0", File: "jei.jar", URL: "https://cdn/jei.jar", Side: SideBoth,
				Dependencies: []Dependency{{ProjectID: "P2", Kind: DepRequired}}},
			"P2": {Project: "P2", Name: "MezzConfig", Version: "0.7.1", File: "mezzconfig.jar", URL: "https://cdn/mezz.jar", Side: SideBoth},
		},
		bodies: map[string][]byte{
			"https://cdn/jei.jar":  jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0")}),
			"https://cdn/mezz.jar": jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("mezzconfig", "0.7.1")}),
		},
	}
	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")

	if _, err := (Runner{Source: source}).InstallMod(context.Background(), inst, "jei", ""); err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if files := modFiles(t, inst); len(files) != 2 {
		t.Errorf("files = %v, want the mod and its beta dependency", files)
	}
}

// covers an optional dependency reported by its name
func TestInstallModOptionalDependencyByName(t *testing.T) {
	t.Parallel()

	source := &fakeModSource{
		releases: map[string]Release{
			"jei": {Project: "P1", Name: "JEI", Version: "1.0.0", File: "jei.jar", URL: "https://cdn/jei.jar", Side: SideBoth,
				Dependencies: []Dependency{{ProjectID: "P9", Kind: DepOptional}}},
		},
		bodies: map[string][]byte{"https://cdn/jei.jar": jarBytes(t, map[string][]byte{"META-INF/mods.toml": forgeManifest("jei", "1.0.0")})},
		names:  map[string]string{"P9": "JourneyMap"},
	}
	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")

	result, err := Runner{Source: source}.InstallMod(context.Background(), inst, "jei", "")
	if err != nil {
		t.Fatalf("InstallMod() error = %v", err)
	}
	if !strings.Contains(result.Note, "optional: JourneyMap") {
		t.Errorf("note = %q, want the project name", result.Note)
	}
}

// covers the outdated check: an update, an up-to-date build, a build ahead of
// the index and a jar Modrinth does not know
func TestOutdatedMods(t *testing.T) {
	t.Parallel()

	inst := modTestInstance(t, PublisherForge, "1.20.1", "47.2.0")
	dir := filepath.Join(inst.DataDir, "mods")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeJarBytes(t, dir, "old.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("oldmod", "1.0.0")})
	writeJarBytes(t, dir, "new.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("newmod", "2.0.0")})
	writeJarBytes(t, dir, "ahead.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("aheadmod", "5.0.0")})
	writeJarBytes(t, dir, "local.jar", map[string][]byte{"META-INF/mods.toml": forgeManifest("localmod", "1.0.0")})

	mods, err := ScanDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	lookup := map[string]Remote{}
	for _, mod := range mods {
		if mod.ID == "localmod" {
			continue
		}
		lookup[mod.SHA512] = Remote{Project: "P-" + mod.ID, Slug: mod.ID}
	}

	day := func(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }
	source := &fakeModSource{
		lookup: lookup,
		releases: map[string]Release{
			"P-oldmod":   {Version: "2.0.0+fabric", Channel: "release", Published: day(2)},
			"P-newmod":   {Version: "1.0.0", Channel: "release", Published: day(1)},
			"P-aheadmod": {Version: "2.0.0", Channel: "release", Published: day(1)},
		},
		any: map[string]Release{
			"P-oldmod":   {Version: "2.0.0+fabric", Channel: "release", Published: day(2)},
			"P-newmod":   {Version: "2.0.0", Channel: "beta", Published: day(2)},
			"P-aheadmod": {Version: "2.0.0", Channel: "release", Published: day(1)},
		},
		history: map[string][]ReleaseNote{
			"P-oldmod": {
				{Version: "1.0.0", Channel: "release", Published: day(1)},
				{Version: "2.0.0+fabric", Channel: "release", Published: day(2)},
				{Version: "2.5.0", Channel: "beta", Published: day(3)},
			},
			"P-newmod": {
				{Version: "1.0.0", Channel: "release", Published: day(1)},
				{Version: "2.0.0", Channel: "beta", Published: day(2)},
			},
			"P-aheadmod": {
				{Version: "2.0.0", Channel: "release", Published: day(1)},
			},
		},
	}

	updates, err := Runner{Source: source}.OutdatedMods(context.Background(), inst)
	if err != nil {
		t.Fatalf("OutdatedMods() error = %v", err)
	}
	byFile := map[string]game.ModUpdate{}
	for _, update := range updates {
		byFile[update.File] = update
	}
	if got := byFile["old.jar"]; got.Status != "update" || !sameVersion(got.Latest, "2.0.0") || got.Channel != "release" {
		t.Errorf("old.jar = %+v", got)
	}
	if got := byFile["new.jar"]; got.Status != "ok" {
		t.Errorf("new.jar = %+v", got)
	}
	if got := byFile["ahead.jar"]; got.Status != "unknown build" {
		t.Errorf("ahead.jar = %+v", got)
	}
	if got := byFile["local.jar"]; got.Status != "not on Modrinth" {
		t.Errorf("local.jar = %+v", got)
	}
}

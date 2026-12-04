package minecraft

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// loaderFetcher serves the maven metadata, the installer and its sha1.
type loaderFetcher struct {
	bodies map[string]string
}

func (f loaderFetcher) Get(_ context.Context, url string) ([]byte, error) {
	body, ok := f.bodies[url]
	if !ok {
		return nil, fmt.Errorf("unexpected url %s", url)
	}
	return []byte(body), nil
}

// loaderCatalog wires the fetcher with the sha1 of the fake installer.
func loaderCatalog(body string) (Catalog, string) {
	sum := sha1.Sum([]byte(body))
	sha := hex.EncodeToString(sum[:])

	installer := neoForgeMaven + "/26.3.0.119/neoforge-26.3.0.119-installer.jar"
	fetch := loaderFetcher{bodies: map[string]string{
		neoForgeMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>26.1.2.130</version>
  <version>26.3.0.118</version>
  <version>26.3.0.119</version>
  <version>21.1.268</version>
</versions></versioning></metadata>`,
		neoForgeLegacyMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions></versions></versioning></metadata>`,
		installer:           body,
		installer + ".sha1": sha + "\n",
	}}
	return NewCatalog(fetch), sha
}

// neoforgeInstance builds an instance whose directories are temporary.
func neoforgeInstance(t *testing.T) instance.Instance {
	t.Helper()
	root := t.TempDir()
	inst, err := instance.New("neo", instance.Options{
		Game:                instance.GameMinecraft,
		MaxPlayers:          10,
		MinecraftPublisher:  PublisherNeoForge,
		MinecraftVersion:    "26.3",
		MinecraftLoader:     "26.3.0.119",
		MinecraftJava:       25,
		MinecraftOnlineMode: true,
		EULA:                true,
		InstallDir:          filepath.Join(root, "files"),
		DataDir:             filepath.Join(root, "data"),
	})
	if err != nil {
		t.Fatalf("instance.New() error = %v", err)
	}
	return inst
}

// covers the NeoForge builds of one game, in maven order
func TestNeoForgeVersions(t *testing.T) {
	t.Parallel()

	catalog, _ := loaderCatalog("installer")
	got, err := catalog.NeoForgeVersions(context.Background(), "26.3")
	if err != nil {
		t.Fatalf("NeoForgeVersions() error = %v", err)
	}
	want := []string{"26.3.0.118", "26.3.0.119"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("versions = %v, want %v", got, want)
	}

	latest, err := catalog.NeoForgeLatest(context.Background(), "26.3")
	if err != nil {
		t.Fatalf("NeoForgeLatest() error = %v", err)
	}
	if latest != "26.3.0.119" {
		t.Errorf("latest = %q", latest)
	}
}

// covers the prefix NeoForge uses for an old and a new game version
func TestNeoForgePrefix(t *testing.T) {
	t.Parallel()

	cases := map[string]string{"26.3": "26.3", "1.21.1": "21.1", "1.20.4": "20.4"}
	for game, want := range cases {
		if got := NeoForgePrefix(game); got != want {
			t.Errorf("NeoForgePrefix(%q) = %q, want %q", game, got, want)
		}
	}
}

// covers a game version NeoForge does not build
func TestNeoForgeVersionsUnknownGame(t *testing.T) {
	t.Parallel()

	catalog, _ := loaderCatalog("installer")
	_, err := catalog.NeoForgeVersions(context.Background(), "1.7.10")
	if !errors.Is(err, ErrVersionNotFound) {
		t.Fatalf("error = %v, want %v", err, ErrVersionNotFound)
	}
}

// fakeRun records the installer command and writes the run script.
type fakeRun struct {
	dir  string
	args []string
	emit bool
}

func (f *fakeRun) run(_ context.Context, dir, _ string, _ io.Writer, args ...string) error {
	f.dir = dir
	f.args = args
	if f.emit {
		return os.WriteFile(filepath.Join(dir, RunScript), []byte("#!/bin/sh\n"), 0o755)
	}
	return nil
}

// covers the loader installing into the data directory through java
func TestInstallNeoForge(t *testing.T) {
	t.Parallel()

	catalog, _ := loaderCatalog("installer bytes")
	inst := neoforgeInstance(t)
	run := &fakeRun{emit: true}

	var out bytes.Buffer
	installer := Installer{Catalog: catalog, Open: fakeOpener{body: "installer bytes"}, Run: run.run}
	if err := installer.Install(context.Background(), inst, &out); err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out.String())
	}

	if run.dir != inst.DataDir {
		t.Errorf("runner dir = %q, want the data directory", run.dir)
	}
	want := "-jar .loader-installer.jar --installServer ."
	if got := strings.Join(run.args, " "); got != want {
		t.Errorf("args = %q, want %q", got, want)
	}
	if _, err := os.Stat(filepath.Join(inst.DataDir, ".loader-installer.jar")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the installer file survived: %v", err)
	}
}

// covers an installer that never writes the run script
func TestInstallNeoForgeWithoutScript(t *testing.T) {
	t.Parallel()

	catalog, _ := loaderCatalog("installer bytes")
	inst := neoforgeInstance(t)
	run := &fakeRun{emit: false}

	err := Installer{Catalog: catalog, Open: fakeOpener{body: "installer bytes"}, Run: run.run}.
		Install(context.Background(), inst, io.Discard)
	if err == nil || !strings.Contains(err.Error(), RunScript) {
		t.Fatalf("error = %v, want it to name %s", err, RunScript)
	}
}

// covers the launch reading the argument file the installer wrote
func TestLaunchNeoForge(t *testing.T) {
	t.Parallel()

	inst := neoforgeInstance(t)
	argsFile := filepath.Join(inst.DataDir, neoForgeArgs("26.3.0.119"))
	if err := os.MkdirAll(filepath.Dir(argsFile), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(argsFile, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	launch, err := (Runner{}).Launch(inst)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	if launch.Dir != inst.DataDir {
		t.Errorf("dir = %q", launch.Dir)
	}
	joined := strings.Join(launch.Args, " ")
	for _, want := range []string{"-Xmx2048M", "@user_jvm_args.txt", "@" + neoForgeArgs("26.3.0.119"), "nogui"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args = %q, missing %q", joined, want)
		}
	}
}

// covers a launch refused until the libraries exist
func TestLaunchNeoForgeWithoutInstall(t *testing.T) {
	t.Parallel()

	inst := neoforgeInstance(t)
	_, err := (Runner{}).Launch(inst)
	if err == nil || !strings.Contains(err.Error(), "install") {
		t.Fatalf("error = %v, want it to name the install command", err)
	}
}

// covers the Forge promotions file, recommended winning over latest
func TestForgeLatest(t *testing.T) {
	t.Parallel()

	fetch := loaderFetcher{bodies: map[string]string{
		forgePromotions: `{"promos":{
			"26.3-latest":"66.1.9","26.3-recommended":"66.1.9",
			"26.2-latest":"65.1.6","26.2-recommended":"65.1.5"}}`,
	}}
	catalog := NewCatalog(fetch)

	got, err := catalog.ForgeLatest(context.Background(), "26.2")
	if err != nil {
		t.Fatalf("ForgeLatest() error = %v", err)
	}
	if got != "65.1.5" {
		t.Errorf("build = %q, want the recommended one", got)
	}

	if _, err := catalog.ForgeLatest(context.Background(), "1.7.10"); !errors.Is(err, ErrVersionNotFound) {
		t.Errorf("error = %v, want %v", err, ErrVersionNotFound)
	}
}

// covers the Forge argument file path
func TestForgeArgs(t *testing.T) {
	t.Parallel()

	want := "libraries/net/minecraftforge/forge/26.3-66.1.9/unix_args.txt"
	got := forgeArgs("26.3", "66.1.9")
	if filepath.ToSlash(got) != want {
		t.Errorf("args = %q, want %q", got, want)
	}
}

// covers NeoForge for 1.20.1, which is published under the Forge artifact name
func TestNeoForgeLegacyLine(t *testing.T) {
	t.Parallel()

	body := "legacy installer"
	sum := sha1.Sum([]byte(body))
	sha := hex.EncodeToString(sum[:])

	legacyMaven := neoForgeLegacyMaven
	installer := legacyMaven + "/1.20.1-47.1.106/forge-1.20.1-47.1.106-installer.jar"
	fetch := loaderFetcher{bodies: map[string]string{
		neoForgeMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>26.3.0.119</version>
</versions></versioning></metadata>`,
		legacyMaven + "/maven-metadata.xml": `<?xml version="1.0"?>
<metadata><versioning><versions>
  <version>1.20.1-47.1.105</version>
  <version>1.20.1-47.1.106</version>
</versions></versioning></metadata>`,
		installer:           body,
		installer + ".sha1": sha + "\n",
	}}
	catalog := NewCatalog(fetch)

	versions, err := catalog.NeoForgeVersions(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("NeoForgeVersions() error = %v", err)
	}
	want := []string{"1.20.1-47.1.105", "1.20.1-47.1.106"}
	if strings.Join(versions, ",") != strings.Join(want, ",") {
		t.Fatalf("versions = %v, want %v", versions, want)
	}

	latest, err := catalog.NeoForgeLatest(context.Background(), "1.20.1")
	if err != nil {
		t.Fatalf("NeoForgeLatest() error = %v", err)
	}
	if latest != "1.20.1-47.1.106" {
		t.Errorf("latest = %q", latest)
	}

	artifact, err := catalog.NeoForgeInstaller(context.Background(), latest)
	if err != nil {
		t.Fatalf("NeoForgeInstaller() error = %v", err)
	}
	if artifact.URL != installer {
		t.Errorf("url = %q, want %q", artifact.URL, installer)
	}
	if artifact.SHA1 != sha {
		t.Errorf("sha1 = %q, want %q", artifact.SHA1, sha)
	}

	wantArgs := filepath.Join("libraries", "net", "neoforged", "forge", "1.20.1-47.1.106", "unix_args.txt")
	if got := neoForgeArgs(latest); got != wantArgs {
		t.Errorf("args = %q, want %q", got, wantArgs)
	}
}

// covers a modern NeoForge build keeping the neoforge artifact name
func TestNeoForgeCoordinates(t *testing.T) {
	t.Parallel()

	cases := map[string]struct {
		group string
		args  string
	}{
		"26.3.0.119": {
			group: "neoforge",
			args:  filepath.Join("libraries", "net", "neoforged", "neoforge", "26.3.0.119", "unix_args.txt"),
		},
		"1.20.1-47.1.106": {
			group: "forge",
			args:  filepath.Join("libraries", "net", "neoforged", "forge", "1.20.1-47.1.106", "unix_args.txt"),
		},
	}
	for version, want := range cases {
		if got := neoForgeGroup(version); got != want.group {
			t.Errorf("neoForgeGroup(%q) = %q, want %q", version, got, want.group)
		}
		if got := neoForgeArgs(version); got != want.args {
			t.Errorf("neoForgeArgs(%q) = %q, want %q", version, got, want.args)
		}
	}
}

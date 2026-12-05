package minecraft

import (
	"bytes"
	"context"
	"crypto/sha1"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// fakeOpener serves one body for any URL.
type fakeOpener struct {
	body string
	err  error
}

func (f fakeOpener) Open(context.Context, string) (io.ReadCloser, error) {
	if f.err != nil {
		return nil, f.err
	}
	return io.NopCloser(strings.NewReader(f.body)), nil
}

// newInstance builds a Minecraft instance whose directories are temporary.
func newInstance(t *testing.T, eula bool) instance.Instance {
	t.Helper()
	return newInstanceWith(t, eula, false)
}

// newInstanceWith builds an instance with the premium switch the test needs.
func newInstanceWith(t *testing.T, eula, online bool) instance.Instance {
	t.Helper()
	root := t.TempDir()
	inst, err := instance.New("java", instance.Options{
		Game:                instance.GameMinecraft,
		MaxPlayers:          20,
		MinecraftPublisher:  PublisherVanilla,
		MinecraftVersion:    "26.3",
		MinecraftJava:       25,
		MinecraftOnlineMode: online,
		EULA:                eula,
		InstallDir:          filepath.Join(root, "files"),
		DataDir:             filepath.Join(root, "data"),
	})
	if err != nil {
		t.Fatalf("instance.New() error = %v", err)
	}
	return inst
}

// catalogFor wires a fake manifest and version document around one jar.
func catalogFor(t *testing.T, jar, sha1Hex string) Catalog {
	t.Helper()
	fetch := &fakeFetcher{bodies: map[string]string{
		manifestURL: `{"versions":[{"id":"26.3","type":"release","url":"https://example.invalid/v26.json"}]}`,
		"https://example.invalid/v26.json": fmt.Sprintf(
			`{"downloads":{"server":{"url":"https://example.invalid/jar","size":%d,"sha1":"%s"}},"javaVersion":{"majorVersion":25}}`,
			len(jar), sha1Hex),
	}}
	return NewCatalog(fetch)
}

// covers a verified download landing as server.jar
func TestInstallWritesJar(t *testing.T) {
	t.Parallel()

	inst := newInstance(t, true)
	jar := "fake server jar\n"
	sum := sha1.Sum([]byte(jar))
	installer := Installer{Catalog: catalogFor(t, jar, fmt.Sprintf("%x", sum)), Open: fakeOpener{body: jar}}

	var out bytes.Buffer
	if err := installer.Install(context.Background(), inst, &out); err != nil {
		t.Fatalf("Install() error = %v", err)
	}

	got, err := os.ReadFile(installer.ServerPath(inst))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != jar {
		t.Errorf("jar = %q, want %q", got, jar)
	}
}

// covers a corrupt download never becoming the installed jar
func TestInstallRejectsBadHash(t *testing.T) {
	t.Parallel()

	inst := newInstance(t, true)
	wrong := strings.Repeat("0", 40)
	installer := Installer{Catalog: catalogFor(t, "expected", wrong), Open: fakeOpener{body: "tampered"}}

	err := installer.Install(context.Background(), inst, io.Discard)
	if !errors.Is(err, ErrHash) {
		t.Fatalf("error = %v, want %v", err, ErrHash)
	}
	if _, statErr := os.Stat(installer.ServerPath(inst)); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("server.jar exists after a bad hash: %v", statErr)
	}
}

// covers a start refused until the licence is accepted
func TestPrepareNeedsEULA(t *testing.T) {
	t.Parallel()

	inst := newInstance(t, false)
	if err := (Runner{}).Prepare(inst); !errors.Is(err, ErrEULA) {
		t.Fatalf("Prepare() error = %v, want %v", err, ErrEULA)
	}
}

// covers the licence and the managed settings, keeping what the player added
func TestPrepareWritesSettings(t *testing.T) {
	t.Parallel()

	inst := newInstance(t, true)
	if err := os.MkdirAll(inst.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(inst.DataDir, PropertiesName)
	handEdited := "# my notes\nmotd=hola\nmax-players=5\n"
	if err := os.WriteFile(path, []byte(handEdited), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := (Runner{}).Prepare(inst); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}

	eula, err := os.ReadFile(filepath.Join(inst.DataDir, EULAName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(eula), "eula=true") {
		t.Errorf("eula.txt = %q", eula)
	}

	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	for _, want := range []string{"# my notes", "motd=hola", "max-players=20", "server-port=25565", "server-ip=", "level-name=world", "online-mode=false"} {
		if !strings.Contains(got, want) {
			t.Errorf("server.properties missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "max-players=5") {
		t.Errorf("server.properties kept the stale limit:\n%s", got)
	}
}

// covers premium accounts staying on when the player asked for them
func TestPrepareKeepsOnlineMode(t *testing.T) {
	t.Parallel()

	inst := newInstanceWith(t, true, true)
	if err := (Runner{}).Prepare(inst); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	body, err := os.ReadFile(filepath.Join(inst.DataDir, PropertiesName))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "online-mode=true") {
		t.Errorf("server.properties:\n%s", body)
	}
}

// covers a reset deleting the three dimensions and nothing else
func TestResetWorld(t *testing.T) {
	t.Parallel()

	inst := newInstance(t, true)
	for _, name := range []string{"world", "world_nether", "world_the_end", "world_backup", "plugins"} {
		if err := os.MkdirAll(filepath.Join(inst.DataDir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	if err := (Runner{}).ResetWorld(inst); err != nil {
		t.Fatalf("ResetWorld() error = %v", err)
	}
	for _, name := range []string{"world", "world_nether", "world_the_end"} {
		if _, err := os.Stat(filepath.Join(inst.DataDir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s survived the reset", name)
		}
	}
	for _, name := range []string{"world_backup", "plugins"} {
		if _, err := os.Stat(filepath.Join(inst.DataDir, name)); err != nil {
			t.Errorf("%s should survive: %v", name, err)
		}
	}
}

// covers the stored heap becoming a JVM flag
func TestHeapMB(t *testing.T) {
	t.Parallel()

	cases := map[string]int{"2g": 2048, "4096m": 4096}
	for memory, want := range cases {
		got, err := heapMB(memory)
		if err != nil {
			t.Fatalf("heapMB(%q) error = %v", memory, err)
		}
		if got != want {
			t.Errorf("heapMB(%q) = %d, want %d", memory, got, want)
		}
	}
}

// covers the extra settings config stores being merged at start
func TestPrepareMergesExtraProperties(t *testing.T) {
	t.Parallel()

	inst := newInstance(t, true)
	inst.Minecraft.Properties = map[string]string{
		"motd":          "servidor de amigos",
		"difficulty":    "hard",
		"view-distance": "8",
	}
	if err := os.MkdirAll(inst.DataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(inst.DataDir, PropertiesName)
	if err := os.WriteFile(path, []byte("motd=old\nfoo=bar\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := (Runner{}).Prepare(inst); err != nil {
		t.Fatalf("Prepare() error = %v", err)
	}
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	got := string(body)
	for _, want := range []string{"motd=servidor de amigos", "difficulty=hard", "view-distance=8", "foo=bar"} {
		if !strings.Contains(got, want) {
			t.Errorf("server.properties missing %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "motd=old") {
		t.Errorf("the stored property did not win:\n%s", got)
	}
}

package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/store"
)

// minecraftModsInstance creates one Forge instance on disk without the network.
func minecraftModsInstance(t *testing.T) instance.Instance {
	return minecraftModsInstanceNamed(t, "mc")
}

// minecraftModsInstanceNamed creates one Forge instance with the given name.
func minecraftModsInstanceNamed(t *testing.T, name string) instance.Instance {
	t.Helper()

	layout := store.New(os.Getenv("GAMEHOST_HOME")).Layout(name)
	inst, err := instance.New(name, instance.Options{
		Game:                instance.GameMinecraft,
		MaxPlayers:          8,
		Port:                25565,
		MinecraftPublisher:  "forge",
		MinecraftVersion:    "1.20.1",
		MinecraftLoader:     "47.2.0",
		MinecraftOnlineMode: true,
		EULA:                true,
		InstallDir:          layout.Files,
		DataDir:             layout.Data,
	})
	if err != nil {
		t.Fatalf("instance.New() error = %v", err)
	}
	if err := store.New(os.Getenv("GAMEHOST_HOME")).Create(inst); err != nil {
		t.Fatalf("store.Create() error = %v", err)
	}
	return inst
}

const jeiToml = `modLoader="javafml"
loaderVersion="[47,)"
[[mods]]
modId="jei"
version="1.0.0"
[[dependencies.jei]]
    modId="minecraft"
    mandatory=true
    versionRange="[1.20.1]"
`

// covers adding, listing and removing a Minecraft jar from the command line
func TestMinecraftModsCommands(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	inst := minecraftModsInstance(t)

	jar := filepath.Join(t.TempDir(), "jei.jar")
	writeTomlTestJar(t, filepath.Dir(jar), filepath.Base(jar), jeiToml)

	out, err := runArgs(t, "mods", "add", "mc", jar)
	if err != nil {
		t.Fatalf("mods add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "added") || !strings.Contains(out, "jei.jar") {
		t.Errorf("mods add output:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(inst.DataDir, "mods", "jei.jar")); err != nil {
		t.Errorf("the jar did not land in the mods folder: %v", err)
	}

	out, err = runArgs(t, "mods", "list", "mc", "--offline")
	if err != nil {
		t.Fatalf("mods list: %v\n%s", err, out)
	}
	for _, want := range []string{"FILE", "jei.jar", "jei", "1.0.0", "unknown", "ok"} {
		if !strings.Contains(out, want) {
			t.Errorf("mods list missing %q:\n%s", want, out)
		}
	}

	out, err = runArgs(t, "mods", "remove", "mc", "jei.jar")
	if err != nil {
		t.Fatalf("mods remove: %v\n%s", err, out)
	}
	if !strings.Contains(out, "removed jei.jar") {
		t.Errorf("mods remove output:\n%s", out)
	}
	if _, err := os.Stat(filepath.Join(inst.DataDir, "mods", "jei.jar")); !os.IsNotExist(err) {
		t.Errorf("the jar is still there: %v", err)
	}

	out, err = runArgs(t, "mods", "list", "mc", "--offline")
	if err != nil {
		t.Fatalf("mods list after remove: %v\n%s", err, out)
	}
	if !strings.Contains(out, "no mods installed") {
		t.Errorf("mods list after remove:\n%s", out)
	}
}

// covers a server without a mod loader refusing the jar commands
func TestMinecraftModsNeedLoader(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())

	layout := store.New(os.Getenv("GAMEHOST_HOME")).Layout("paper")
	inst, err := instance.New("paper", instance.Options{
		Game:                instance.GameMinecraft,
		MaxPlayers:          8,
		Port:                25565,
		MinecraftPublisher:  "paper",
		MinecraftVersion:    "1.20.1",
		MinecraftOnlineMode: true,
		EULA:                true,
		InstallDir:          layout.Files,
		DataDir:             layout.Data,
	})
	if err != nil {
		t.Fatalf("instance.New() error = %v", err)
	}
	if err := store.New(os.Getenv("GAMEHOST_HOME")).Create(inst); err != nil {
		t.Fatalf("store.Create() error = %v", err)
	}

	out, err := runArgs(t, "mods", "list", "paper", "--offline")
	if err == nil {
		t.Fatalf("mods list accepted a Paper server:\n%s", out)
	}
	if !strings.Contains(err.Error(), "fabric, forge or neoforge") {
		t.Errorf("error = %v", err)
	}
}

// covers the outdated table
func TestWriteModUpdates(t *testing.T) {
	t.Parallel()

	var out strings.Builder
	err := writeModUpdates(&out, []game.ModUpdate{
		{File: "jei.jar", Name: "JEI", Current: "1.0.0", Latest: "2.0.0", Channel: "release", Status: "update"},
		{File: "api.jar", Name: "API", Current: "1.0.0", Status: "ok"},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"FILE", "jei.jar", "2.0.0", "release", "update", "ok"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("table missing %q:\n%s", want, out.String())
		}
	}
}

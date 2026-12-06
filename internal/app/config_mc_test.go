package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/backup"
	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/store"
	"github.com/syberfoxx/gamehost/internal/tui"
)

// covers editing the Minecraft settings and the extra server.properties keys
func TestMinecraftConfig(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	minecraftModsInstance(t)

	out, err := runArgs(t, "config", "mc",
		"--max-players", "5",
		"--online-mode=false",
		"--property", "motd=hola",
		"--property", "view-distance=8",
		"--property", "simulation-distance=6",
	)
	if err != nil {
		t.Fatalf("config: %v\n%s", err, out)
	}
	for _, want := range []string{"max players", "premium", "property motd", "hola", "property view-distance", "property simulation-distance"} {
		if !strings.Contains(out, want) {
			t.Errorf("config output missing %q:\n%s", want, out)
		}
	}

	loaded, err := store.New(os.Getenv("GAMEHOST_HOME")).Load("mc")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.MaxPlayers != 5 || loaded.Minecraft.OnlineMode {
		t.Errorf("instance = %+v", loaded)
	}
	if got := loaded.Minecraft.Properties; got["motd"] != "hola" || got["view-distance"] != "8" || got["simulation-distance"] != "6" {
		t.Errorf("properties = %v", got)
	}

	// A managed key is refused instead of being overwritten at the next start.
	out, err = runArgs(t, "config", "mc", "--property", "max-players=9")
	if err == nil {
		t.Fatalf("config accepted a managed property:\n%s", out)
	}
	if !strings.Contains(err.Error(), "managed by") {
		t.Errorf("error = %v", err)
	}
}

// covers a game that has no server.properties refusing the flag
func TestPropertyRejectedForOtherGames(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())

	if _, err := runArgs(t, "create", "ck"); err != nil {
		t.Fatalf("create: %v", err)
	}
	out, err := runArgs(t, "config", "ck", "--property", "motd=hola")
	if err == nil {
		t.Fatalf("config accepted --property for Core Keeper:\n%s", out)
	}
	if !strings.Contains(err.Error(), "--property") {
		t.Errorf("error = %v", err)
	}
}

// covers the lobby settings parser for the Minecraft rows
func TestMinecraftSettingsFromForm(t *testing.T) {
	t.Parallel()

	inst := instance.Instance{
		Name: "mc",
		Game: instance.GameMinecraft,
		Minecraft: &instance.MinecraftSettings{
			Publisher: "fabric", Version: "1.20.1", LoaderVersion: "0.15.0", EULA: true, OnlineMode: true,
		},
	}
	opts, err := updateOptions(inst, tui.Settings{
		Game:               instance.GameMinecraft,
		MaxPlayers:         "6",
		Port:               "25565",
		Memory:             "2g",
		OnlineMode:         "no",
		Motd:               "hola",
		Difficulty:         "hard",
		ViewDistance:       "8",
		SimulationDistance: "6",
	})
	if err != nil {
		t.Fatalf("updateOptions() error = %v", err)
	}
	if opts.MaxPlayers != 6 || opts.MinecraftOnlineMode {
		t.Errorf("options = %+v", opts)
	}
	want := map[string]string{"motd": "hola", "difficulty": "hard", "view-distance": "8", "simulation-distance": "6"}
	for key, value := range want {
		if opts.MinecraftProperties[key] != value {
			t.Errorf("property %s = %q, want %q", key, opts.MinecraftProperties[key], value)
		}
	}
}

// covers the pre-update archive leaving out what the installer rebuilds
func TestMinecraftArchiveSkipsLibraries(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	inst := minecraftModsInstance(t)

	for name, body := range map[string]string{
		"world/level.dat":   "world",
		"mods/jei.jar":      "mod",
		"libraries/a.jar":   "lib",
		".fabric/cache.bin": "cache",
	} {
		path := filepath.Join(inst.DataDir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The scheduled backup (empty prefix) and the pre-update safety archive
	// both leave out what the installer rebuilds.
	for _, prefix := range []string{"", "pre-update_"} {
		res, err := archiveData(store.New(os.Getenv("GAMEHOST_HOME")), inst, prefix)
		if err != nil {
			t.Fatalf("archiveData(%q) error = %v", prefix, err)
		}
		out := t.TempDir()
		if err := backup.Restore(res.Path, out); err != nil {
			t.Fatalf("Restore() error = %v", err)
		}
		for _, want := range []string{"world/level.dat", "mods/jei.jar"} {
			if _, err := os.Stat(filepath.Join(out, want)); err != nil {
				t.Errorf("archive %q is missing %s: %v", prefix, want, err)
			}
		}
		for _, gone := range []string{"libraries/a.jar", ".fabric/cache.bin"} {
			if _, err := os.Stat(filepath.Join(out, gone)); !os.IsNotExist(err) {
				t.Errorf("%s travelled in the %q archive: %v", gone, prefix, err)
			}
		}
	}
}

// covers config rewriting the player files when the account mode changes
func TestConfigOnlineModeRewritesPlayers(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	inst := minecraftModsInstance(t)

	for name, body := range map[string]string{
		"whitelist.json": `[{"uuid":"00000000-0000-0000-0000-000000000000","name":"Steve"}]`,
		"ops.json":       `[{"uuid":"11111111-1111-1111-1111-111111111111","name":"Alex","level":4,"bypassesPlayerLimit":false}]`,
	} {
		if err := os.WriteFile(filepath.Join(inst.DataDir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	out, err := runArgs(t, "config", "mc", "--online-mode=false")
	if err != nil {
		t.Fatalf("config: %v\n%s", err, out)
	}
	if !strings.Contains(out, "player UUIDs updated") {
		t.Errorf("config output:\n%s", out)
	}
	whitelist, err := os.ReadFile(filepath.Join(inst.DataDir, "whitelist.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(whitelist), "5627dd98-e6be-3c21-b8a8-e92344183641") {
		t.Errorf("whitelist = %s", whitelist)
	}
	ops, err := os.ReadFile(filepath.Join(inst.DataDir, "ops.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(ops), "36532b5e-c442-3dbb-a24c-c7e55d0f979a") || !strings.Contains(string(ops), `"level": 4`) {
		t.Errorf("ops = %s", ops)
	}
}

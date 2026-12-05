package app

import (
	"os"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/store"
)

// covers the whitelist and ops commands end to end
func TestMinecraftPlayersCommands(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	minecraftModsInstance(t)

	// The helper creates a premium instance; an offline UUID needs no network.
	if _, err := runArgs(t, "config", "mc", "--online-mode=false"); err != nil {
		t.Fatalf("config: %v", err)
	}

	out, err := runArgs(t, "whitelist", "mc", "add", "Steve")
	if err != nil {
		t.Fatalf("whitelist add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Steve") || !strings.Contains(out, "5627dd98-e6be-3c21-b8a8-e92344183641") {
		t.Errorf("whitelist add output:\n%s", out)
	}

	out, err = runArgs(t, "ops", "mc", "add", "Alex", "--level", "3")
	if err != nil {
		t.Fatalf("ops add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "level 3") {
		t.Errorf("ops add output:\n%s", out)
	}

	out, err = runArgs(t, "whitelist", "mc", "list")
	if err != nil {
		t.Fatalf("whitelist list: %v\n%s", err, out)
	}
	for _, want := range []string{"WHITELIST", "disabled", "Steve", "OPERATORS", "Alex", "level 3"} {
		if !strings.Contains(out, want) {
			t.Errorf("list missing %q:\n%s", want, out)
		}
	}

	out, err = runArgs(t, "whitelist", "mc", "on")
	if err != nil {
		t.Fatalf("whitelist on: %v\n%s", err, out)
	}
	loaded, err := store.New(os.Getenv("GAMEHOST_HOME")).Load("mc")
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Minecraft.Properties["white-list"] != "true" || loaded.Minecraft.Properties["enforce-whitelist"] != "true" {
		t.Errorf("properties = %v", loaded.Minecraft.Properties)
	}

	out, err = runArgs(t, "whitelist", "mc", "list")
	if err != nil {
		t.Fatalf("whitelist list: %v\n%s", err, out)
	}
	if !strings.Contains(out, "enabled") {
		t.Errorf("the whitelist is not reported enabled:\n%s", out)
	}

	if _, err := runArgs(t, "whitelist", "mc", "remove", "Steve"); err != nil {
		t.Fatalf("whitelist remove: %v", err)
	}
	if _, err := runArgs(t, "ops", "mc", "remove", "Alex"); err != nil {
		t.Fatalf("ops remove: %v", err)
	}
	out, err = runArgs(t, "whitelist", "mc", "list")
	if err != nil {
		t.Fatalf("whitelist list: %v\n%s", err, out)
	}
	if strings.Contains(out, "Steve") || strings.Contains(out, "Alex") {
		t.Errorf("a player survived the removal:\n%s", out)
	}
}

// covers a game without player lists refusing the command
func TestPlayersNeedMinecraft(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())

	if _, err := runArgs(t, "create", "ck"); err != nil {
		t.Fatalf("create: %v", err)
	}
	out, err := runArgs(t, "whitelist", "ck", "list")
	if err == nil {
		t.Fatalf("whitelist accepted Core Keeper:\n%s", out)
	}
	if !strings.Contains(err.Error(), "whitelist") {
		t.Errorf("error = %v", err)
	}
}

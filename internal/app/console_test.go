package app

import (
	"os"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/minecraft"
	"github.com/syberfoxx/gamehost/internal/process"
	"github.com/syberfoxx/gamehost/internal/store"
)

// runningTestInstance creates an instance whose stored state says it is up.
func runningTestInstance(t *testing.T) (instance.Instance, *store.Store) {
	t.Helper()

	inst := minecraftModsInstance(t)
	return inst, markRunning(t, inst)
}

// markRunning fakes a live supervisor and its console for one instance.
func markRunning(t *testing.T, inst instance.Instance) *store.Store {
	t.Helper()

	s := store.New(os.Getenv("GAMEHOST_HOME"))
	if err := s.SaveState(inst.Name, instance.State{Phase: instance.PhaseRunning, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	control, err := process.OpenControl((minecraft.Runner{}).ConsolePath(inst))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	return s
}

// covers sending a command to a running server
func TestCmdWhileRunning(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	inst, _ := runningTestInstance(t)

	out, err := runArgs(t, "cmd", "mc", "save-all")
	if err != nil {
		t.Fatalf("cmd: %v\n%s", err, out)
	}
	if !strings.Contains(out, "sent to mc: save-all") {
		t.Errorf("cmd output:\n%s", out)
	}

	// A command to a stopped server is refused.
	minecraftModsInstanceNamed(t, "off")
	out, err = runArgs(t, "cmd", "off", "save-all")
	if err == nil {
		t.Fatalf("cmd accepted a stopped server:\n%s", out)
	}
	if !strings.Contains(err.Error(), "not running") {
		t.Errorf("error = %v", err)
	}

	// The console path changes nothing on disk.
	if _, err := os.Stat(inst.DataDir); err != nil {
		t.Fatal(err)
	}
}

// covers whitelist and ops using the console while the server runs
func TestPlayersWhileRunningUseConsole(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	inst, _ := runningTestInstance(t)

	out, err := runArgs(t, "whitelist", "mc", "add", "Steve")
	if err != nil {
		t.Fatalf("whitelist add: %v\n%s", err, out)
	}
	if !strings.Contains(out, `sent "whitelist add Steve"`) {
		t.Errorf("output = %q", out)
	}
	if _, err := os.Stat(inst.DataDir + "/whitelist.json"); !os.IsNotExist(err) {
		t.Errorf("the file was written while the server runs: %v", err)
	}

	out, err = runArgs(t, "ops", "mc", "add", "Steve", "--level", "3")
	if err == nil {
		t.Fatalf("ops add accepted a level while running:\n%s", out)
	}

	out, err = runArgs(t, "ops", "mc", "add", "Steve")
	if err != nil {
		t.Fatalf("ops add: %v\n%s", err, out)
	}
	if !strings.Contains(out, `sent "op Steve"`) {
		t.Errorf("output = %q", out)
	}
}

// covers an offline server storing the offline UUID and reloading it
func TestOfflineWhitelistWhileRunning(t *testing.T) {
	t.Setenv("GAMEHOST_HOME", t.TempDir())
	inst := minecraftModsInstance(t)
	if _, err := runArgs(t, "config", "mc", "--online-mode=false"); err != nil {
		t.Fatalf("config: %v", err)
	}
	markRunning(t, inst)

	out, err := runArgs(t, "whitelist", "mc", "add", "Steve")
	if err != nil {
		t.Fatalf("whitelist add: %v\n%s", err, out)
	}
	if !strings.Contains(out, "offline UUID") || !strings.Contains(out, "5627dd98-e6be-3c21-b8a8-e92344183641") {
		t.Errorf("output = %q", out)
	}
	body, err := os.ReadFile(inst.DataDir + "/whitelist.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), "5627dd98-e6be-3c21-b8a8-e92344183641") {
		t.Errorf("whitelist = %s", body)
	}

	// The console op would store the Mojang UUID, so an offline server refuses it.
	out, err = runArgs(t, "ops", "mc", "add", "Steve")
	if err == nil {
		t.Fatalf("ops add accepted an offline running server:\n%s", out)
	}
	if !strings.Contains(err.Error(), "online-mode=false") {
		t.Errorf("error = %v", err)
	}
}

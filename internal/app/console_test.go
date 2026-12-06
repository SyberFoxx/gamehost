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
	s := store.New(os.Getenv("GAMEHOST_HOME"))
	if err := s.SaveState(inst.Name, instance.State{Phase: instance.PhaseRunning, PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	control, err := process.OpenControl((minecraft.Runner{}).ConsolePath(inst))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = control.Close() })
	return inst, s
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

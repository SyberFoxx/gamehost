package minecraft

import (
	"path/filepath"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// covers the control file and the clean shutdown command
func TestConsole(t *testing.T) {
	t.Parallel()

	inst := instance.Instance{Name: "mc", DataDir: "/data/mc"}
	if got := (Runner{}).ConsolePath(inst); got != filepath.Join("/data/mc", ConsoleFile) {
		t.Errorf("ConsolePath() = %q", got)
	}
	if got := (Runner{}).StopCommands(inst); len(got) != 1 || got[0] != "stop" {
		t.Errorf("StopCommands() = %v", got)
	}
}

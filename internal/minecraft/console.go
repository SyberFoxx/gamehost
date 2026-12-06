package minecraft

import (
	"path/filepath"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// ConsoleFile is the fifo the server reads console commands from.
const ConsoleFile = "gamehost.control"

// ConsolePath returns the control file of one instance. Minecraft reads
// commands from its standard input, and the supervisor hands it this fifo.
func (Runner) ConsolePath(inst instance.Instance) string {
	return filepath.Join(inst.DataDir, ConsoleFile)
}

// StopCommands ends the server cleanly. `stop` saves the world and shuts the
// server down, which is the command the server documents.
func (Runner) StopCommands(instance.Instance) []string {
	return []string{"stop"}
}

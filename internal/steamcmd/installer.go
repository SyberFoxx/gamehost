package steamcmd

import (
	"context"
	"fmt"
	"io"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// App is the game.Installer of a server that SteamCMD downloads.
type App struct {
	// ID is the Steam application.
	ID string
	// Args builds the SteamCMD arguments that install into dir.
	Args func(dir string) []string
	// Server returns the server entry point inside an install directory.
	Server func(dir string) string
}

// Install locates SteamCMD and runs it over the instance install directory.
func (a App) Install(ctx context.Context, inst instance.Instance, out io.Writer) error {
	path, err := Locate()
	if err != nil {
		return fmt.Errorf("%w: install SteamCMD or set %s", err, EnvPath)
	}
	return Runner{Path: path}.Run(ctx, out, a.Args(inst.InstallDir)...)
}

// ServerPath returns the server entry point inside an install directory.
func (a App) ServerPath(dir string) string { return a.Server(dir) }

package steamcmd

import (
	"context"
	"fmt"
	"io"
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

// Install locates SteamCMD and runs it over the install directory.
func (a App) Install(ctx context.Context, dir string, out io.Writer) error {
	path, err := Locate()
	if err != nil {
		return fmt.Errorf("%w: install SteamCMD or set %s", err, EnvPath)
	}
	return Runner{Path: path}.Run(ctx, out, a.Args(dir)...)
}

// ServerPath returns the server entry point inside an install directory.
func (a App) ServerPath(dir string) string { return a.Server(dir) }

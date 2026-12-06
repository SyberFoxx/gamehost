// Package game describes the game-specific parts of an install and a launch.
package game

import (
	"context"
	"io"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// Launch is one server command line.
type Launch struct {
	Path string
	Args []string
	Dir  string
	// Extra lists additional processes that belong to the same launch, such
	// as a second game shard. They join the primary process group, so one
	// stop signal reaches every one of them.
	Extra []Launch
}

// Installer downloads the server files of one game and reports where they landed.
// SteamCMD is one implementation; a game distributed outside Steam brings its own.
type Installer interface {
	// Install downloads or updates the server files of one instance, streaming
	// the progress a person would read to out.
	Install(ctx context.Context, inst instance.Instance, out io.Writer) error
	// ServerPath returns the server entry point of one instance. Most drivers
	// keep it under the install directory; a launcher that needs its libraries
	// next to the world keeps it under the data directory.
	ServerPath(inst instance.Instance) string
}

// Preparer writes the configuration files a server reads at startup.
// The launch calls it before the process starts, so a driver that keeps its
// settings in files of its own owns the write instead of the CLI.
type Preparer interface {
	Prepare(inst instance.Instance) error
}

// Validator checks the settings a launch would apply without writing a file.
// A command that changes a running instance uses it to refuse an impossible
// value before it stops the server.
type Validator interface {
	Validate(inst instance.Instance) error
}

// Runner turns an instance into a launch and reports how players join it.
type Runner interface {
	Launch(inst instance.Instance) (Launch, error)
	SessionID(inst instance.Instance) string
	Join(inst instance.Instance) (label, value string)
}

// Admin is one entry of a server admin list, in the shape the terminal shows.
type Admin struct {
	ID         string
	Name       string
	Privileges string
}

// AdminStore reads and writes the admin list a server owns. Core Keeper keeps
// a JSON file with Steam IDs and privileges; Don't Starve Together keeps one
// Klei ID per line. The CLI and the lobby only see this interface.
type AdminStore interface {
	Admins(inst instance.Instance) ([]Admin, error)
	AddAdmin(inst instance.Instance, id, name string, limited bool) (bool, error)
	RemoveAdmin(inst instance.Instance, id string) error
}

// Mods is the mod configuration a server reads at startup.
// Workshop lists Steam Workshop ids; Enabled lists the mod ids to load.
type Mods struct {
	Workshop []string
	Enabled  []string
}

// ModStore reads and writes the mod list a server owns. Only games whose
// server reads mods from a file implement it.
type ModStore interface {
	Mods(inst instance.Instance) (Mods, error)
	SaveMods(inst instance.Instance, mods Mods) error
}

// ModFile is one file or folder a folder-based mod game loads.
type ModFile struct {
	File    string
	ID      string
	Name    string
	Version string
	// Side is client, server, both or unknown.
	Side string
	// Status is "ok" or the first blocker the scanner reports.
	Status string
}

// ModInstall reports what one add did.
type ModInstall struct {
	File         string
	Name         string
	Version      string
	Dependencies []string
	Replaced     []string
	// Note carries an honest caveat, such as an unknown side.
	Note string
}

// ModChoice is one hit of a mod index search.
type ModChoice struct {
	Slug      string
	Name      string
	Side      string
	Downloads int64
}

// ModManager manages the mod files a server loads from a folder: jars for
// Minecraft, one folder per mod for Core Keeper. ref is a jar, a Modrinth
// slug or URL, or a local path, whichever the driver understands. The games
// whose server reads an id list implement ModStore instead.
type ModManager interface {
	InstalledMods(ctx context.Context, inst instance.Instance, offline bool) ([]ModFile, error)
	InstallMod(ctx context.Context, inst instance.Instance, ref, version string) (ModInstall, error)
	RemoveMod(ctx context.Context, inst instance.Instance, ref string, offline bool) (string, error)
}

// ModFinder searches the index for the mods this server can run.
type ModFinder interface {
	FindMods(ctx context.Context, inst instance.Instance, query string, limit int) ([]ModChoice, error)
}

// ModUpdate compares one installed jar with the newest build the server can run.
type ModUpdate struct {
	File    string
	Name    string
	Current string
	Latest  string
	Channel string
	Status  string
}

// ModUpdater lists the installed jars and whether a newer build exists.
type ModUpdater interface {
	OutdatedMods(ctx context.Context, inst instance.Instance) ([]ModUpdate, error)
}

// Player is one entry of a server's whitelist or ops file.
type Player struct {
	Name  string
	UUID  string
	Level int
}

// Players is the player lists a server owns.
type Players struct {
	Whitelist []Player
	Ops       []Player
	Enabled   bool
}

// PackImport reports what one .mrpack import did.
type PackImport struct {
	Installed []string
	Skipped   []string
	Failed    []string
	Overrides []string
	Notes     []string
}

// PackImporter installs the jars and overrides of one Modrinth pack.
type PackImporter interface {
	ImportPack(ctx context.Context, inst instance.Instance, path string) (PackImport, error)
}

// PlayerUUIDRewriter recalculates the stored UUIDs after a mode change.
type PlayerUUIDRewriter interface {
	RewritePlayerUUIDs(ctx context.Context, inst instance.Instance, online bool) error
}

// PlayerStore reads and writes the whitelist and ops lists of a server.
type PlayerStore interface {
	Players(inst instance.Instance) (Players, error)
	AddPlayer(ctx context.Context, inst instance.Instance, list, name string, level int) (Player, error)
	RemovePlayer(inst instance.Instance, list, name string) (bool, error)
}

// WorldResetter can discard a game's generated world data so the next start
// creates a new world from the generation settings the player already owns.
type WorldResetter interface {
	ResetWorld(inst instance.Instance) error
}

// Console is a server that reads commands from its standard input, which
// gamehost feeds from a control file. Project Zomboid takes its admin commands
// that way and asks to be stopped with `save` and `quit` instead of a signal.
// A game without a console keeps the process-signal stop.
type Console interface {
	// ConsolePath returns the control file this instance's launch reads.
	ConsolePath(inst instance.Instance) string
	// StopCommands returns the lines that end the server cleanly, in order.
	StopCommands(inst instance.Instance) []string
}

// Registration pairs a game with its driver.
type Registration struct {
	Game      string
	Label     string // display name for people, never a command-line value
	Installer Installer
	Runner    Runner
}

package tui

import (
	"fmt"
	"strings"
)

// Workbook settings the mods folder screens use.
const (
	folderFormatZip    = "zip"
	folderFormatMrpack = "mrpack"
)

// FolderBackend reads and packs a folder of mod jars. It is optional: a backend
// without it simply leaves the two menu entries out of order.
type FolderBackend struct {
	// Scan reads every jar and reports one row per mod.
	Scan func(folder, game, loader string) (FolderReport, error)
	// Pack writes a pack and returns where it landed.
	Pack func(settings PackSettings) (string, error)
}

// FolderReport is what a scan found.
type FolderReport struct {
	Rows   [][2]string
	Footer string
}

// PackSettings is one pack to write.
type PackSettings struct {
	Folder  string
	Game    string
	Loader  string
	Format  string
	Include string
	Out     string
	Name    string
}

// newScanForm asks for a folder and shows what it holds.
func newScanForm(backend FolderBackend) screen {
	fields := []formField{
		textField("folder", "Folder", "where the jars are, such as ~/.minecraft/mods", ""),
		textField("version", "Minecraft", "the version the folder is meant for, such as 26.3", ""),
		textField("loader", "Fabric loader", "optional; checks the loader requirement too", ""),
	}

	return &form{
		title:  "Mods folder",
		cli:    "gamehost mods scan",
		fields: fields,
		submit: func(values map[string]string) (string, screen, error) {
			folder := strings.TrimSpace(values["folder"])
			report, err := backend.Scan(folder, strings.TrimSpace(values["version"]), strings.TrimSpace(values["loader"]))
			if err != nil {
				return "", nil, err
			}
			return "read " + folder, newReport("Mods · "+folder, report.Rows, report.Footer), nil
		},
	}
}

// newPackForm asks what the pack should carry and writes it.
func newPackForm(backend FolderBackend) screen {
	fields := []formField{
		textField("folder", "Folder", "where the jars are, such as ~/.minecraft/mods", ""),
		textField("version", "Minecraft", "the version the pack pins, such as 26.3", ""),
		textField("loader", "Fabric loader", "optional; a launcher installs it for the player", ""),
		choiceField("include", "Mods", "server-only mods never travel to a client pack", "all",
			choice{"all", "all of them"},
			choice{"server", "only the server side"},
			choice{"client", "only the client side"}),
		choiceField("format", "Format", "mrpack needs Prism, ATLauncher or the Modrinth app", folderFormatZip,
			choice{folderFormatZip, "zip (the friend copies the jars)"},
			choice{folderFormatMrpack, "mrpack (the launcher installs everything)"}),
		textField("out", "Output", "folder to write the pack into, empty uses this one", "."),
		textField("name", "Name", "empty uses the folder name", ""),
	}

	return &form{
		title:  "Pack mods",
		cli:    "gamehost mods pack",
		fields: fields,
		submit: func(values map[string]string) (string, screen, error) {
			path, err := backend.Pack(PackSettings{
				Folder:  strings.TrimSpace(values["folder"]),
				Game:    strings.TrimSpace(values["version"]),
				Loader:  strings.TrimSpace(values["loader"]),
				Format:  values["format"],
				Include: values["include"],
				Out:     strings.TrimSpace(values["out"]),
				Name:    strings.TrimSpace(values["name"]),
			})
			if err != nil {
				return "", nil, err
			}
			return fmt.Sprintf("wrote %s", path), nil, nil
		},
	}
}

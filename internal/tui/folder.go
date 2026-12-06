package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// Pack formats the form offers, matching the command flags.
const (
	folderFormatZip    = "zip"
	folderFormatMrpack = "mrpack"
	folderFormatBoth   = "both"
)

// FolderBackend reads and packs a folder of mod jars. It is optional: a backend
// without it leaves the two menu entries without a screen behind them.
type FolderBackend struct {
	// Scan reads every jar and reports what it holds.
	Scan func(settings ScanSettings) (FolderReport, error)
	// Write writes a pack and returns what it carried.
	Write func(settings PackSettings, keepUnknown bool) (PackOutcome, error)
}

// ScanSettings is one folder to read, with the target to check it against.
type ScanSettings struct {
	Folder string
	Game   string
	// Publisher is the loader the server runs; empty checks only the jars.
	Publisher string
	Loader    string
	Java      int
	Offline   bool
}

// PackOutcome reports what a written pack contains.
type PackOutcome struct {
	Path     string
	Paths    []string
	Mods     int
	Embedded int
	LeftOut  int
}

// FolderReport is what a scan found.
type FolderReport struct {
	Rows [][2]string
	// Notes carry the sections the command prints: missing dependencies and
	// mods installed twice.
	Notes []string
	// Total, Blocked and Unknown are the counts the pack review needs.
	Total   int
	Blocked int
	Unknown int
	Footer  string
}

// PackSettings is one pack to write.
type PackSettings struct {
	Folder string
	Game   string
	// Publisher is the loader the pack installs; empty detects it from the jars.
	Publisher string
	Loader    string
	Format    string
	Include   string
	Out       string
	Name      string
}

// newScanForm asks for a folder and shows what it holds.
func newScanForm(backend FolderBackend) screen {
	fields := []formField{
		textField("folder", "Folder", "where the jars are, such as ~/.minecraft/mods", ""),
		textField("version", "Minecraft", "the version the folder is meant for, such as 26.3", ""),
		loaderKindField("the server's loader; a jar of another one is a blocker", ""),
		textField("loader", "Loader version", "optional; checks the loader build too", ""),
		textField("java", "Java", "optional; the major the server runs, such as 25", ""),
		choiceField("side", "Show", "hide the mods the other side does not need", "all",
			choice{"all", "every mod"},
			choice{"server", "only the server side"},
			choice{"client", "only the client side"}),
		choiceField("modrinth", "Modrinth", "asks the index for the curated side and the downloads", "yes",
			choice{"yes", "check online"},
			choice{"no", "offline, trust only the jars"}),
	}

	return &form{
		title:  "Mods folder",
		cli:    "gamehost mods scan",
		fields: fields,
		submit: func(values map[string]string) (string, screen, error) {
			folder := strings.TrimSpace(values["folder"])
			java, _ := strconv.Atoi(strings.TrimSpace(values["java"]))
			report, err := backend.Scan(ScanSettings{
				Folder:    folder,
				Game:      strings.TrimSpace(values["version"]),
				Publisher: values["publisher"],
				Loader:    strings.TrimSpace(values["loader"]),
				Java:      java,
				Offline:   values["modrinth"] == "no",
			})
			if err != nil {
				return "", nil, err
			}
			rows := filterRows(report.Rows, values["side"])
			return "read " + folder, newReport("Mods · "+folder, rows, report.Notes, report.Footer), nil
		},
	}
}

// loaderKindField is the row that names the loader, or leaves it to the jars.
// It is a choice and not text, because the name has to match what the driver
// understands.
func loaderKindField(desc, def string) formField {
	return choiceField("publisher", "Loader", desc, def,
		choice{"", "detect from the jars"},
		choice{"fabric", "Fabric"},
		choice{"neoforge", "NeoForge"},
		choice{"forge", "Forge"})
}

// loaderKindLabel names the loader a pack installs.
func loaderKindLabel(kind string) string {
	if kind == "" {
		return "from the jars"
	}
	return kind
}

// filterRows keeps the rows of one side, using the side as the first word of
// the second column.
func filterRows(rows [][2]string, side string) [][2]string {
	if side == "" || side == "all" {
		return rows
	}
	out := make([][2]string, 0, len(rows))
	for _, row := range rows {
		switch {
		case side == "server" && strings.HasPrefix(row[1], SideServerLabel):
			continue
		case side == "client" && strings.HasPrefix(row[1], SideClientLabel):
			continue
		}
		out = append(out, row)
	}
	return out
}

// Side labels the report prints, kept in one place so the filter and the rows
// never disagree.
const (
	SideClientLabel = "client"
	SideServerLabel = "server"
)

// newPackForm asks what the pack should carry and reviews it before writing.
func newPackForm(backend FolderBackend) screen {
	fields := []formField{
		textField("folder", "Folder", "where the jars are, such as ~/.minecraft/mods", ""),
		textField("version", "Minecraft", "the version the pack pins, such as 26.3", ""),
		loaderKindField("the loader the pack installs; empty reads it from the jars", ""),
		textField("loader", "Loader version", "the build the pack pins; an mrpack needs it", ""),
		choiceField("include", "Mods", "server-only mods never travel to a client pack", "all",
			choice{"all", "all of them"},
			choice{"server", "only the server side"},
			choice{"client", "only the client side"}),
		choiceField("format", "Format", "mrpack needs Prism, ATLauncher or the Modrinth app", folderFormatZip,
			choice{folderFormatZip, "zip (the friend copies the jars)"},
			choice{folderFormatMrpack, "mrpack (the launcher installs everything)"},
			choice{folderFormatBoth, "both (a zip and an mrpack)"}),
		choiceField("modrinth", "Modrinth", "an offline pack carries every jar inside", "yes",
			choice{"yes", "check online"},
			choice{"no", "offline, embed every jar"}),
		textField("out", "Output", "folder to write the pack into, empty uses this one", "."),
		textField("name", "Name", "empty uses the folder name", ""),
	}

	return &form{
		title:  "Pack mods",
		cli:    "gamehost mods pack",
		fields: fields,
		submit: func(values map[string]string) (string, screen, error) {
			settings := PackSettings{
				Folder:    strings.TrimSpace(values["folder"]),
				Game:      strings.TrimSpace(values["version"]),
				Publisher: values["publisher"],
				Loader:    strings.TrimSpace(values["loader"]),
				Format:    values["format"],
				Include:   values["include"],
				Out:       strings.TrimSpace(values["out"]),
				Name:      strings.TrimSpace(values["name"]),
			}
			report, err := backend.Scan(ScanSettings{
				Folder:    settings.Folder,
				Game:      settings.Game,
				Publisher: settings.Publisher,
				Loader:    settings.Loader,
				Offline:   values["modrinth"] == "no",
			})
			if err != nil {
				return "", nil, err
			}
			return "review " + settings.Folder,
				newPackReview(backend, settings, report), nil
		},
	}
}

// packReview is the step between the questions and the file: it says what the
// pack will carry, how many mods have no side, and lets the player decide.
type packReview struct {
	backend   FolderBackend
	settings  PackSettings
	report    FolderReport
	keep      bool
	busy      bool
	width     int
	written   bool
	lastWrite PackOutcome
}

// pathsOf lists the files a pack wrote, falling back to the single path.
func pathsOf(outcome PackOutcome) []string {
	if len(outcome.Paths) > 0 {
		return outcome.Paths
	}
	if outcome.Path != "" {
		return []string{outcome.Path}
	}
	return nil
}

// newPackReview returns the review of one pack.
func newPackReview(backend FolderBackend, settings PackSettings, report FolderReport) *packReview {
	return &packReview{backend: backend, settings: settings, report: report}
}

// Init has nothing to load.
func (p *packReview) Init() tea.Cmd { return nil }

// Update handles the decision and the write.
func (p *packReview) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case packWrittenMsg:
		p.busy = false
		if msg.err != nil {
			return p, reportErr(msg.err)
		}
		p.written = true
		p.lastWrite = msg.outcome
		return p, report("wrote %s", strings.Join(pathsOf(msg.outcome), ", "))

	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "backspace":
			return p, pop()
		case "u":
			p.keep = !p.keep
			return p, nil
		case "enter":
			if p.busy {
				return p, nil
			}
			p.busy = true
			write := p.backend.Write
			settings, keep := p.settings, p.keep
			return p, func() tea.Msg {
				outcome, err := write(settings, keep)
				return packWrittenMsg{outcome: outcome, err: err}
			}
		}
	}
	return p, nil
}

// packWrittenMsg carries the result of writing a pack.
type packWrittenMsg struct {
	outcome PackOutcome
	err     error
}

// View draws the summary, the unclassified mods and the keys.
func (p *packReview) View(width, _ int) string {
	rows := [][2]string{
		{"folder", p.settings.Folder},
		{"minecraft", p.settings.Game},
		{"loader", loaderKindLabel(p.settings.Publisher)},
		{"mods", includeLabel(p.settings.Include)},
		{"format", p.settings.Format},
		{"output", p.settings.Out},
		{"found", fmt.Sprintf("%d jars, %d cannot run, %d without a side", p.report.Total, p.report.Blocked, p.report.Unknown)},
	}

	labelWidth := 0
	for _, row := range rows {
		labelWidth = max(labelWidth, textWidth(row[0]))
	}
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, dimStyle.Render(padRight(row[0], labelWidth))+"  "+row[1])
	}

	body := titleStyle.Render("Pack review")
	body += "\n\n" + strings.Join(lines, "\n")

	if p.report.Footer != "" {
		body += "\n\n" + dimStyle.Render(p.report.Footer)
	}

	if p.report.Unknown > 0 && p.settings.Include != "all" {
		state := "no, they stay out"
		if p.keep {
			state = "yes, they travel anyway"
		}
		body += "\n\n" + fmt.Sprintf("%d mods have no side", p.report.Unknown)
		body += "\n" + dimStyle.Render("include them: ") + state
	}

	if p.written {
		summary := fmt.Sprintf("wrote %s", strings.Join(pathsOf(p.lastWrite), ", "))
		body += "\n\n" + summary
		body += "\n" + fmt.Sprintf("mods %d, inside %d, left out %d",
			p.lastWrite.Mods, p.lastWrite.Embedded, p.lastWrite.LeftOut)
	}
	body += "\n\n" + dimStyle.Render(p.footer())
	return clipBlock(box(body, width), width)
}

// footer is the key line of the review.
func (p *packReview) footer() string {
	if p.busy {
		return "writing…"
	}
	if p.report.Unknown > 0 && p.settings.Include != "all" {
		return "enter write    u toggle unclassified    esc back"
	}
	return "enter write    esc back"
}

// Keys describes the review shortcuts.
func (p *packReview) Keys() []KeyHelp {
	return []KeyHelp{
		{"enter", "write the pack", "gamehost mods pack"},
		{"u", "keep or drop the mods without a side", ""},
		{"esc", "back to the questions", ""},
	}
}

// includeLabel spells an include value for the review.
func includeLabel(include string) string {
	switch include {
	case "server":
		return "only the server side"
	case "client":
		return "only the client side"
	default:
		return "all of them"
	}
}

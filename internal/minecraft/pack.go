package minecraft

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Pack formats a client can install.
const (
	PackZip    = "zip"
	PackMrpack = "mrpack"
	// PackBoth writes the plain zip and the launcher package in one run.
	PackBoth = "both"
)

// Which mods a pack carries.
const (
	IncludeAll    = "all"
	IncludeServer = "server"
	IncludeClient = "client"
)

// PackRequest describes one pack to write.
type PackRequest struct {
	// Name is the pack name shown by a launcher and used for the file.
	Name string
	// Game and Loader are the versions the pack pins.
	Game   string
	Loader string
	// Format is PackZip or PackMrpack.
	Format string
	// Include is IncludeAll, IncludeServer or IncludeClient.
	Include string
	// KeepUnknown carries the mods nobody could classify, which the caller
	// asked about before writing.
	KeepUnknown bool
	// Folder is where the scanned jars live; they are copied from here.
	Folder string
	// OutDir is where the pack is written.
	OutDir string
	// LoaderKind pins the loader the pack installs; empty detects it from the
	// jars, which is right whenever the folder holds a single loader.
	LoaderKind string
	// Mods are the scanned jars, already identified against Modrinth.
	Mods []Mod
}

// PackResult reports what one pack contains.
type PackResult struct {
	Path string
	// Paths lists every file written; one entry unless the format was both.
	Paths []string
	// Mods is how many jars the pack carries.
	Mods int
	// Embedded is how many had no Modrinth download and travel inside the pack.
	Embedded int
}

// BuildPack writes one pack, or both formats in one run.
func BuildPack(req PackRequest) (PackResult, error) {
	if req.Format != PackBoth {
		return buildPack(req)
	}

	zipRequest := req
	zipRequest.Format = PackZip
	zipResult, err := buildPack(zipRequest)
	if err != nil {
		return PackResult{}, err
	}
	mrpackRequest := req
	mrpackRequest.Format = PackMrpack
	mrpackResult, err := buildPack(mrpackRequest)
	if err != nil {
		_ = os.Remove(zipResult.Path)
		return PackResult{}, err
	}
	zipResult.Paths = []string{zipResult.Path, mrpackResult.Path}
	return zipResult, nil
}

// buildPack writes exactly one format.
func buildPack(req PackRequest) (PackResult, error) {
	switch req.Format {
	case PackZip, PackMrpack:
	default:
		return PackResult{}, fmt.Errorf("format %q must be %s or %s", req.Format, PackZip, PackMrpack)
	}
	if req.Name == "" {
		return PackResult{}, fmt.Errorf("a pack needs a name")
	}
	if req.Game == "" {
		return PackResult{}, fmt.Errorf("a pack needs a Minecraft version")
	}
	if err := os.MkdirAll(req.OutDir, 0o755); err != nil {
		return PackResult{}, fmt.Errorf("create output directory: %w", err)
	}

	selected := SelectMods(req.Mods, req.Include, req.KeepUnknown)

	kind := req.LoaderKind
	detected, err := DetectLoader(selected)
	switch {
	case kind == "" && err == nil:
		kind = detected
	case kind == "":
		// Nothing says which loader this is, and a pack has to say.
		return PackResult{}, err
	case errors.Is(err, ErrLoaderUnknown):
		// The jars say nothing; the request decides.
	case err != nil:
		// A folder holding two loaders is refused even when one was named.
		return PackResult{}, err
	case detected != kind:
		return PackResult{}, fmt.Errorf("the folder holds %s jars but the pack names %s",
			loaderName(detected), loaderName(kind))
	}
	switch kind {
	case LoaderFabric, LoaderForge, LoaderNeoForge:
	default:
		return PackResult{}, fmt.Errorf("loader %q must be fabric, neoforge or forge", kind)
	}
	req.LoaderKind = kind

	// A launcher cannot install a loader nobody named a version for.
	if req.Format == PackMrpack && req.Loader == "" {
		return PackResult{}, fmt.Errorf("an .mrpack needs the %s version so the launcher installs it: pass --loader",
			loaderName(kind))
	}

	result := PackResult{Mods: len(selected)}
	for _, mod := range selected {
		if mod.Remote == nil || mod.Remote.URL == "" {
			result.Embedded++
		}
	}

	name := safeName(req.Name)
	extension := ".zip"
	if req.Format == PackMrpack {
		extension = ".mrpack"
	}
	path := filepath.Join(req.OutDir, name+extension)

	file, err := os.Create(path)
	if err != nil {
		return PackResult{}, fmt.Errorf("create %s: %w", path, err)
	}
	defer func() { _ = file.Close() }()

	writer := zip.NewWriter(file)
	if req.Format == PackMrpack {
		err = writeMrpack(writer, req, selected)
	} else {
		err = writeZip(writer, req, selected)
	}
	if err != nil {
		_ = writer.Close()
		return PackResult{}, err
	}
	if err := writer.Close(); err != nil {
		return PackResult{}, fmt.Errorf("finish %s: %w", path, err)
	}
	result.Path = path
	result.Paths = []string{path}
	return result, nil
}

// SelectMods keeps the jars a pack of one side needs. A mod nobody could
// classify is left out of a one-sided pack, because guessing it would put a
// server mod in a client folder or the other way around.
func SelectMods(mods []Mod, include string, keepUnknown bool) []Mod {
	out := make([]Mod, 0, len(mods))
	for _, mod := range mods {
		if mod.Problem != "" || mod.File == "" {
			continue
		}
		side, _ := mod.Sides()
		switch include {
		case IncludeServer:
			if side == SideClient {
				continue
			}
			if side == SideUnknown && !keepUnknown {
				continue
			}
		case IncludeClient:
			if side == SideServer {
				continue
			}
			if side == SideUnknown && !keepUnknown {
				continue
			}
		}
		out = append(out, mod)
	}
	return out
}

// writeZip writes the plain pack: the jars, the config the player already has
// next to them and a short readme.
func writeZip(writer *zip.Writer, req PackRequest, mods []Mod) error {
	for _, mod := range mods {
		if err := copyInto(writer, filepath.Join(req.Folder, mod.File), "mods/"+mod.File); err != nil {
			return err
		}
	}
	if err := copyConfig(writer, req.Folder); err != nil {
		return err
	}
	return addFile(writer, "LEEME.txt", readme(req, mods, PackZip))
}

// writeMrpack writes the Modrinth pack: an index with downloads and hashes, and
// the jars Modrinth does not know under overrides, which is how the format
// carries a local file.
func writeMrpack(writer *zip.Writer, req PackRequest, mods []Mod) error {
	type mrpackFile struct {
		Path      string            `json:"path"`
		Hashes    map[string]string `json:"hashes"`
		Env       map[string]string `json:"env,omitempty"`
		Downloads []string          `json:"downloads"`
		FileSize  int64             `json:"fileSize"`
	}
	index := struct {
		FormatVersion int               `json:"formatVersion"`
		Game          string            `json:"game"`
		VersionID     string            `json:"versionId"`
		Name          string            `json:"name"`
		Files         []mrpackFile      `json:"files"`
		Dependencies  map[string]string `json:"dependencies"`
	}{
		FormatVersion: 1,
		Game:          "minecraft",
		VersionID:     safeName(req.Name),
		Name:          req.Name,
		Files:         make([]mrpackFile, 0, len(mods)),
		Dependencies:  map[string]string{"minecraft": req.Game},
	}
	if req.Loader != "" {
		if key := dependencyKey(req.LoaderKind); key != "" {
			index.Dependencies[key] = req.Loader
		}
	}

	for _, mod := range mods {
		side, _ := mod.Sides()
		env := map[string]string{"client": "required", "server": "required"}
		switch side {
		case SideClient:
			env = map[string]string{"client": "required", "server": "unsupported"}
		case SideServer:
			env = map[string]string{"client": "unsupported", "server": "required"}
		}

		if mod.Remote != nil && mod.Remote.URL != "" {
			index.Files = append(index.Files, mrpackFile{
				Path:      "mods/" + mod.File,
				Hashes:    map[string]string{"sha1": mod.Remote.SHA1, "sha512": mod.Remote.SHA512},
				Env:       env,
				Downloads: []string{mod.Remote.URL},
				FileSize:  mod.Remote.Size,
			})
			continue
		}
		// No download means the file has to travel inside the pack.
		if err := copyInto(writer, filepath.Join(req.Folder, mod.File), "overrides/mods/"+mod.File); err != nil {
			return err
		}
	}
	if err := copyConfigUnder(writer, req.Folder, "overrides/config"); err != nil {
		return err
	}

	body, err := json.MarshalIndent(index, "", "  ")
	if err != nil {
		return fmt.Errorf("encode the pack index: %w", err)
	}
	if err := addFile(writer, "modrinth.index.json", string(body)+"\n"); err != nil {
		return err
	}
	return addFile(writer, "LEEME.txt", readme(req, mods, PackMrpack))
}

// copyInto writes one file from disk into the archive.
func copyInto(writer *zip.Writer, source, name string) error {
	body, err := os.ReadFile(source)
	if err != nil {
		return fmt.Errorf("read %s: %w", source, err)
	}
	return addFile(writer, name, string(body))
}

// addFile writes one entry.
func addFile(writer *zip.Writer, name, body string) error {
	entry, err := writer.Create(name)
	if err != nil {
		return fmt.Errorf("add %s: %w", name, err)
	}
	if _, err := entry.Write([]byte(body)); err != nil {
		return fmt.Errorf("write %s: %w", name, err)
	}
	return nil
}

// copyConfig copies a config folder that sits next to the scanned mods.
func copyConfig(writer *zip.Writer, folder string) error {
	return copyConfigUnder(writer, folder, "config")
}

// copyConfigUnder copies <folder>/config into the given prefix when it exists.
func copyConfigUnder(writer *zip.Writer, folder, prefix string) error {
	root := filepath.Join(folder, "config")
	info, err := os.Stat(root)
	if err != nil || !info.IsDir() {
		return nil
	}
	return filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		return copyInto(writer, path, filepath.Join(prefix, relative))
	})
}

// readme explains how a friend installs the pack.
func readme(req PackRequest, mods []Mod, format string) string {
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n\n", req.Name)
	fmt.Fprintf(&out, "Minecraft %s con %s", req.Game, packLoaderName(req.LoaderKind))
	if req.Loader != "" {
		fmt.Fprintf(&out, " %s", req.Loader)
	}
	out.WriteString("\n\n")
	fmt.Fprintf(&out, "Incluye %d mods.\n\n", len(mods))

	if format == PackMrpack {
		out.WriteString("Este es un pack de Modrinth (.mrpack).\n")
		out.WriteString("Abrilo con Prism Launcher, ATLauncher o la app de Modrinth: el launcher\n")
		fmt.Fprintf(&out, "instala Minecraft, %s y los mods solo.\n", loaderName(req.LoaderKind))
		return out.String()
	}

	out.WriteString("Como instalarlo:\n")
	fmt.Fprintf(&out, "  1. Instala %s", loaderName(req.LoaderKind))
	if req.Loader != "" {
		fmt.Fprintf(&out, " %s", req.Loader)
	}
	fmt.Fprintf(&out, " para Minecraft %s.\n", req.Game)
	out.WriteString("  2. Copia la carpeta mods/ dentro de tu carpeta .minecraft.\n")
	out.WriteString("  3. Si el pack trae config/, copiala tambien.\n")
	fmt.Fprintf(&out, "  4. Abre el launcher de %s y entra al servidor.\n\n", loaderName(req.LoaderKind))
	out.WriteString("Los mods que son solo del servidor no estan incluidos.\n")
	return out.String()
}

// ErrLoaderUnknown reports a folder whose jars do not say which loader they
// belong to, so the caller has to name it.
var ErrLoaderUnknown = errors.New("the folder does not say which loader it belongs to")

// DetectLoader reports the loader the jars belong to. An empty folder or one
// holding only unreadable jars says nothing (ErrLoaderUnknown), and a folder
// holding more than one loader is refused, because a pack installs exactly one.
func DetectLoader(mods []Mod) (string, error) {
	seen := make(map[string]bool, 3)
	for _, mod := range mods {
		if mod.Loader != "" {
			seen[mod.Loader] = true
		}
	}
	switch len(seen) {
	case 0:
		return "", fmt.Errorf("%w: pass the publisher (fabric, neoforge or forge)", ErrLoaderUnknown)
	case 1:
		for loader := range seen {
			return loader, nil
		}
	}
	loaders := make([]string, 0, len(seen))
	for loader := range seen {
		loaders = append(loaders, loader)
	}
	sort.Strings(loaders)
	return "", fmt.Errorf("the folder mixes %s; a pack installs one loader", strings.Join(loaders, " and "))
}

// dependencyKey is the name a launcher expects in the pack dependencies.
func dependencyKey(kind string) string {
	switch kind {
	case LoaderFabric:
		return "fabric-loader"
	case LoaderNeoForge:
		return "neoforge"
	case LoaderForge:
		return "forge"
	default:
		return ""
	}
}

// packLoaderName is how the readme names a loader. Fabric kept its full name
// in the text every earlier pack carried, so it stays.
func packLoaderName(kind string) string {
	if kind == LoaderFabric {
		return "Fabric Loader"
	}
	return loaderName(kind)
}

// safeName turns a pack name into a file name.
func safeName(name string) string {
	lower := strings.ToLower(strings.TrimSpace(name))
	var out strings.Builder
	for _, r := range lower {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-', r == '_':
			out.WriteRune(r)
		case r == ' ' || r == '.':
			out.WriteRune('-')
		}
	}
	if out.Len() == 0 {
		return "pack"
	}
	return out.String()
}

package minecraft

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/syberfoxx/gamehost/internal/atomicfile"
	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// mrpackIndex is the part of modrinth.index.json the importer reads.
type mrpackIndex struct {
	Game  string `json:"game"`
	Files []struct {
		Path      string            `json:"path"`
		Hashes    map[string]string `json:"hashes"`
		Env       map[string]string `json:"env"`
		Downloads []string          `json:"downloads"`
	} `json:"files"`
	Dependencies map[string]string `json:"dependencies"`
}

// ImportPack installs the jars and the overrides of one .mrpack. A file that
// fails is reported and does not stop the rest; a pack for another game or
// loader is refused before anything is written.
func (r Runner) ImportPack(ctx context.Context, inst instance.Instance, path string) (game.PackImport, error) {
	loader, gameVersion, err := modTarget(inst)
	if err != nil {
		return game.PackImport{}, err
	}
	reader, err := zip.OpenReader(path)
	if err != nil {
		return game.PackImport{}, fmt.Errorf("open %s: %w", filepath.Base(path), err)
	}
	defer func() { _ = reader.Close() }()

	index, err := readMrpackIndex(&reader.Reader, path)
	if err != nil {
		return game.PackImport{}, err
	}
	if index.Game != "minecraft" {
		return game.PackImport{}, fmt.Errorf("%s is a %q pack, not a Minecraft one", filepath.Base(path), index.Game)
	}
	if got := index.Dependencies["minecraft"]; got != gameVersion {
		return game.PackImport{}, fmt.Errorf("%s pins Minecraft %s, this server runs %s", filepath.Base(path), got, gameVersion)
	}
	packLoader, packVersion, ok := packLoader(index.Dependencies)
	if !ok {
		return game.PackImport{}, fmt.Errorf("%s names no mod loader, and a server needs one", filepath.Base(path))
	}
	if packLoader != loader {
		return game.PackImport{}, fmt.Errorf("%s is a %s pack, this server runs %s",
			filepath.Base(path), loaderName(packLoader), loaderName(loader))
	}
	if !sameLoaderBuild(inst.Minecraft.LoaderVersion, packVersion) {
		return game.PackImport{}, fmt.Errorf("%s pins %s %s, this server runs %s",
			filepath.Base(path), loaderName(packLoader), packVersion, inst.Minecraft.LoaderVersion)
	}

	dir := modsPath(inst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return game.PackImport{}, fmt.Errorf("create the mods folder: %w", err)
	}
	existing := make(map[string]string)
	if mods, err := ScanDir(dir); err == nil {
		for _, mod := range mods {
			existing[mod.File] = mod.SHA512
		}
	}

	result := game.PackImport{}
	for _, file := range index.Files {
		if !strings.HasPrefix(file.Path, "mods/") {
			result.Notes = append(result.Notes, "skipped "+file.Path+": not a mod")
			continue
		}
		name := filepath.Base(file.Path)
		if !strings.EqualFold(filepath.Ext(name), ".jar") {
			result.Notes = append(result.Notes, "skipped "+file.Path+": not a jar")
			continue
		}
		if file.Env["server"] == "unsupported" {
			result.Skipped = append(result.Skipped, name+" (client-only)")
			continue
		}
		hash := file.Hashes["sha512"]
		if hash == "" {
			result.Failed = append(result.Failed, name+": the index publishes no sha512")
			continue
		}
		if existing[name] == hash {
			result.Skipped = append(result.Skipped, name+" (already there)")
			continue
		}
		if len(file.Downloads) == 0 || file.Downloads[0] == "" {
			result.Failed = append(result.Failed, name+": the index has no download")
			continue
		}

		release := Release{File: name, URL: file.Downloads[0], SHA512: hash, Side: SideBoth}
		if err := downloadMod(ctx, r.opener(), release, filepath.Join(dir, name)); err != nil {
			result.Failed = append(result.Failed, name+": "+err.Error())
			continue
		}
		existing[name] = hash
		result.Installed = append(result.Installed, name)
	}

	overrides, notes, err := extractOverrides(&reader.Reader, inst.DataDir)
	if err != nil {
		return game.PackImport{}, err
	}
	result.Overrides = overrides
	result.Notes = append(result.Notes, notes...)
	return result, nil
}

// readMrpackIndex finds and decodes modrinth.index.json.
func readMrpackIndex(reader *zip.Reader, path string) (mrpackIndex, error) {
	for _, file := range reader.File {
		if file.Name != "modrinth.index.json" {
			continue
		}
		body, err := readEntryLimit(file, maxBody)
		if err != nil {
			return mrpackIndex{}, fmt.Errorf("read modrinth.index.json: %w", err)
		}
		var index mrpackIndex
		if err := json.Unmarshal(body, &index); err != nil {
			return mrpackIndex{}, fmt.Errorf("decode modrinth.index.json: %w", err)
		}
		return index, nil
	}
	return mrpackIndex{}, fmt.Errorf("%s has no modrinth.index.json", filepath.Base(path))
}

// packLoader names the loader a pack pins, in a fixed order.
func packLoader(dependencies map[string]string) (string, string, bool) {
	for _, key := range []struct {
		name string
		kind string
	}{
		{"fabric-loader", LoaderFabric},
		{"forge", LoaderForge},
		{"neoforge", LoaderNeoForge},
	} {
		if version, ok := dependencies[key.name]; ok && version != "" {
			return key.kind, version, true
		}
	}
	return "", "", false
}

// sameLoaderBuild compares the instance build with the pack pin, accepting the
// legacy NeoForge ids that carry the game as a prefix.
func sameLoaderBuild(instanceBuild, packBuild string) bool {
	if strings.EqualFold(instanceBuild, packBuild) {
		return true
	}
	return strings.HasSuffix(instanceBuild, "-"+packBuild) || strings.HasSuffix(packBuild, "-"+instanceBuild)
}

// extractOverrides copies the pack's override trees into the data directory.
// `overrides/` is the shared base, `client-overrides/` is applied on top (its
// mods are client-only and are skipped, like the manager does), and
// `server-overrides/` wins last. Any entry that escapes the data directory is
// refused.
func extractOverrides(reader *zip.Reader, dataDir string) ([]string, []string, error) {
	root, err := filepath.Abs(dataDir)
	if err != nil {
		return nil, nil, err
	}
	// Later trees overwrite earlier ones, so the last write wins per path.
	written := make(map[string]bool)
	var notes []string
	for _, tree := range []string{"overrides/", "client-overrides/", "server-overrides/"} {
		for _, file := range reader.File {
			if !strings.HasPrefix(file.Name, tree) {
				continue
			}
			rel := strings.TrimPrefix(file.Name, tree)
			rel = filepath.Clean(filepath.FromSlash(rel))
			if rel == "." || rel == "" {
				continue
			}
			if tree == "client-overrides/" && strings.HasPrefix(filepath.ToSlash(rel), "mods/") {
				notes = append(notes, "skipped client-only mod "+filepath.Base(rel))
				continue
			}
			target := filepath.Join(root, rel)
			if target != root && !strings.HasPrefix(target, root+string(os.PathSeparator)) {
				notes = append(notes, "refused override "+file.Name+": outside the data directory")
				continue
			}
			if file.FileInfo().IsDir() {
				if err := os.MkdirAll(target, 0o755); err != nil {
					return nil, notes, fmt.Errorf("create override directory %s: %w", rel, err)
				}
				continue
			}
			body, err := readEntryLimit(file, maxBody)
			if err != nil {
				notes = append(notes, "skipped override "+file.Name+": "+err.Error())
				continue
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return nil, notes, fmt.Errorf("create override directory: %w", err)
			}
			if err := atomicfile.Replace(target, body, 0o644); err != nil {
				return nil, notes, fmt.Errorf("write override %s: %w", rel, err)
			}
			written[filepath.ToSlash(rel)] = true
		}
	}
	names := make([]string, 0, len(written))
	for name := range written {
		names = append(names, name)
	}
	slices.Sort(names)
	return names, notes, nil
}

// opener is the streaming client a pack download uses.
func (r Runner) opener() Opener {
	if r.Open != nil {
		return openerFunc(r.Open)
	}
	return HTTPOpener{}
}

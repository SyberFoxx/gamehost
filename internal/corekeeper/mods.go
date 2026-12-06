package corekeeper

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// ManifestFile is the manifest every Core Keeper mod folder carries.
const ManifestFile = "ModManifest.json"

// ModsPath returns the folder the dedicated server scans for mods. The loader
// logs `loaded mod <name> at <this folder>/<name>` for every folder it reads,
// and the data directory's own mods folder only holds configuration files.
func ModsPath(inst instance.Instance) string {
	return filepath.Join(inst.InstallDir, "CoreKeeperServer_Data", "StreamingAssets", "Mods")
}

// Manifest is the part of ModManifest.json the manager reads. Unknown fields
// are ignored, so a richer manifest still installs.
type Manifest struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ReadManifest reads the manifest of one mod folder.
func ReadManifest(dir string) (Manifest, error) {
	body, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Manifest{}, fmt.Errorf("no %s", ManifestFile)
		}
		return Manifest{}, err
	}
	var manifest Manifest
	if err := json.Unmarshal(body, &manifest); err != nil {
		return Manifest{}, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	if strings.TrimSpace(manifest.Name) == "" {
		return Manifest{}, fmt.Errorf("%s has no name", ManifestFile)
	}
	return manifest, nil
}

// InstalledMods lists the mod folders the server would load. A folder without
// a readable manifest stays in the list with the problem as its status, so the
// player sees the broken mod instead of a silently shorter list.
func (Runner) InstalledMods(_ context.Context, inst instance.Instance, _ bool) ([]game.ModFile, error) {
	dir := ModsPath(inst)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}

	files := make([]game.ModFile, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		file := game.ModFile{File: entry.Name(), Side: "unknown"}
		manifest, err := ReadManifest(filepath.Join(dir, entry.Name()))
		if err != nil {
			file.Status = err.Error()
		} else {
			file.Name = manifest.Name
			file.Version = manifest.Version
			file.Status = "ok"
		}
		files = append(files, file)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].File < files[j].File })
	return files, nil
}

// InstallMod installs one local .zip or one folder. Core Keeper has no mod
// index in gamehost, so ref is a path and the file carries its own version.
func (Runner) InstallMod(_ context.Context, inst instance.Instance, ref, version string) (game.ModInstall, error) {
	if strings.TrimSpace(version) != "" {
		return game.ModInstall{}, fmt.Errorf("--version is not used by Core Keeper: the .zip or folder carries its own version")
	}
	source := strings.TrimSpace(ref)
	if source == "" {
		return game.ModInstall{}, fmt.Errorf("mods add needs the path of a .zip or a folder")
	}
	info, err := os.Stat(source)
	if err != nil {
		return game.ModInstall{}, fmt.Errorf("read %s: %w", source, err)
	}

	assets := filepath.Dir(ModsPath(inst))
	if err := os.MkdirAll(assets, 0o755); err != nil {
		return game.ModInstall{}, err
	}
	temp, err := os.MkdirTemp(assets, ".mods-new-")
	if err != nil {
		return game.ModInstall{}, err
	}
	defer os.RemoveAll(temp) // harmless once the folder was renamed into place

	switch {
	case info.IsDir():
		err = copyModDir(source, temp)
	case strings.EqualFold(filepath.Ext(source), ".zip"):
		err = extractMod(source, temp)
	default:
		return game.ModInstall{}, fmt.Errorf("%s is neither a folder nor a .zip", source)
	}
	if err != nil {
		return game.ModInstall{}, err
	}

	manifest, err := ReadManifest(temp)
	if err != nil {
		return game.ModInstall{}, fmt.Errorf("%s: %w", source, err)
	}
	return placeMod(inst, temp, manifest, filepath.Base(source))
}

// RemoveMod drops one mod folder, matched by its folder or by its manifest
// name. A stopped server is the caller's rule, like every other mod command.
func (Runner) RemoveMod(_ context.Context, inst instance.Instance, ref string, _ bool) (string, error) {
	dir := ModsPath(inst)
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("no mods installed in %s", dir)
		}
		return "", err
	}

	want := strings.TrimSpace(ref)
	if want == "" {
		return "", fmt.Errorf("mods remove needs a mod folder or name")
	}
	var byName []string
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if strings.EqualFold(entry.Name(), want) {
			return removeModDir(dir, entry.Name())
		}
		if manifest, err := ReadManifest(filepath.Join(dir, entry.Name())); err == nil &&
			strings.EqualFold(manifest.Name, want) {
			byName = append(byName, entry.Name())
		}
	}

	switch len(byName) {
	case 0:
		return "", fmt.Errorf("%s is not a mod in %s", want, dir)
	case 1:
		return removeModDir(dir, byName[0])
	default:
		sort.Strings(byName)
		return "", fmt.Errorf("%q matches more than one mod: %s", want, strings.Join(byName, ", "))
	}
}

// removeModDir deletes one installed mod folder and reports its name.
func removeModDir(dir, folder string) (string, error) {
	if err := os.RemoveAll(filepath.Join(dir, folder)); err != nil {
		return "", fmt.Errorf("remove %s: %w", folder, err)
	}
	return folder, nil
}

// movedFolder is one existing folder set aside while the new one takes its place.
type movedFolder struct {
	from string
	to   string
}

// placeMod moves a staged mod into its folder, replacing an earlier install
// in one step. The folder with the same slug and any other folder carrying
// the same manifest name are set aside first, so a manual install cannot
// leave two copies loading, and the old folders only disappear after the new
// one is in place.
func placeMod(inst instance.Instance, temp string, manifest Manifest, fallback string) (game.ModInstall, error) {
	dir := ModsPath(inst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return game.ModInstall{}, err
	}

	slug := modSlug(manifest.Name)
	if slug == "" {
		slug = modSlug(strings.TrimSuffix(fallback, filepath.Ext(fallback)))
	}
	if slug == "" {
		slug = "mod"
	}
	target := filepath.Join(dir, slug)

	folders := []string{target}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return game.ModInstall{}, err
	}
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		folder := filepath.Join(dir, entry.Name())
		if folder == target {
			continue
		}
		if other, err := ReadManifest(folder); err == nil && strings.EqualFold(other.Name, manifest.Name) {
			folders = append(folders, folder)
		}
	}

	assets := filepath.Dir(dir)
	var moved []movedFolder
	restore := func() {
		for i := len(moved) - 1; i >= 0; i-- {
			_ = os.Rename(moved[i].to, moved[i].from)
		}
	}
	for i, folder := range folders {
		if _, err := os.Stat(folder); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			restore()
			return game.ModInstall{}, err
		}
		backup := filepath.Join(assets, fmt.Sprintf(".mods-old-%s-%d", filepath.Base(temp), i))
		if err := os.Rename(folder, backup); err != nil {
			restore()
			return game.ModInstall{}, fmt.Errorf("replace %s: %w", filepath.Base(folder), err)
		}
		moved = append(moved, movedFolder{from: folder, to: backup})
	}

	if err := os.Rename(temp, target); err != nil {
		restore()
		return game.ModInstall{}, fmt.Errorf("install %s: %w", slug, err)
	}

	replaced := make([]string, 0, len(moved))
	for _, folder := range moved {
		replaced = append(replaced, filepath.Base(folder.from))
		_ = os.RemoveAll(folder.to)
	}
	return game.ModInstall{
		File:     slug,
		Name:     manifest.Name,
		Version:  manifest.Version,
		Replaced: replaced,
		Note:     "the server and every client must run the same mods; a client-only mod can keep the dedicated server from starting; dependencies are not installed automatically",
	}, nil
}

// modSlug turns a mod name into a readable folder name.
func modSlug(name string) string {
	var out strings.Builder
	dash := false
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_':
			out.WriteRune(r)
			dash = false
		default:
			if !dash {
				out.WriteByte('-')
				dash = true
			}
		}
	}
	return strings.Trim(out.String(), "-.")
}

// extractMod unpacks one mod .zip into dir. The manifest may sit at the zip
// root or inside a single top-level folder, and every entry stays inside dir.
func extractMod(source, dir string) error {
	reader, err := zip.OpenReader(source)
	if err != nil {
		return fmt.Errorf("read %s: %w", source, err)
	}
	defer reader.Close()

	prefix, err := modRoot(reader.File)
	if err != nil {
		return fmt.Errorf("%s: %w", source, err)
	}
	for _, file := range reader.File {
		name := path.Clean(strings.TrimPrefix(file.Name, "./"))
		if ignoredEntry(name) || !strings.HasPrefix(name, prefix) {
			continue
		}
		rel := strings.TrimPrefix(name, prefix)
		if rel == "" || rel == "." {
			continue
		}
		if path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") {
			return fmt.Errorf("%s: entry %q escapes the mod folder", source, file.Name)
		}
		target := filepath.Join(dir, filepath.FromSlash(rel))
		if !within(dir, target) {
			return fmt.Errorf("%s: entry %q escapes the mod folder", source, file.Name)
		}
		if file.FileInfo().IsDir() {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return err
			}
			continue
		}
		if file.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s: entry %q is a symbolic link", source, file.Name)
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return err
		}
		if err := writeEntry(file, target); err != nil {
			return err
		}
	}
	return nil
}

// modRoot finds the prefix that holds the manifest: empty for the zip root,
// or one top-level folder. More than one manifest is ambiguous.
func modRoot(files []*zip.File) (string, error) {
	roots := map[string]bool{}
	for _, file := range files {
		name := path.Clean(strings.TrimPrefix(file.Name, "./"))
		if ignoredEntry(name) || file.FileInfo().IsDir() || path.Base(name) != ManifestFile {
			continue
		}
		roots[strings.TrimSuffix(name, ManifestFile)] = true
	}

	switch len(roots) {
	case 0:
		return "", fmt.Errorf("the .zip has no %s", ManifestFile)
	case 1:
		for prefix := range roots {
			if strings.Count(prefix, "/") > 1 {
				return "", fmt.Errorf("the .zip nests %s too deep (%s)", ManifestFile, prefix)
			}
			return prefix, nil
		}
	}
	return "", fmt.Errorf("the .zip carries more than one %s", ManifestFile)
}

// ignoredEntry reports the archive junk a person does not mean to install.
func ignoredEntry(name string) bool {
	return name == ".DS_Store" || strings.HasPrefix(name, "__MACOSX/")
}

// within reports whether target stays below root.
func within(root, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// writeEntry writes one zip entry to target.
func writeEntry(file *zip.File, target string) error {
	in, err := file.Open()
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyModDir copies a folder mod into the staging directory. Symbolic links
// are refused: a mod is data the server reads, not a pointer somewhere else.
func copyModDir(source, target string) error {
	return filepath.WalkDir(source, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if ignoredEntry(filepath.ToSlash(rel)) {
			if entry.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		dest := filepath.Join(target, rel)
		if entry.IsDir() {
			return os.MkdirAll(dest, 0o755)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symbolic link", name)
		}
		return copyModFile(name, dest)
	})
}

// copyModFile copies one file of a folder mod.
func copyModFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return err
	}
	defer in.Close()

	out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

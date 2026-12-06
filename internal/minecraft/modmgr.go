package minecraft

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// maxModInstalls caps one add, so a dependency loop cannot fill the disk.
const maxModInstalls = 64

// modsPath is where the server reads its jars: the launch runs with the data
// directory as working directory.
func modsPath(inst instance.Instance) string {
	return filepath.Join(inst.DataDir, "mods")
}

// modTarget is the loader and game a Minecraft instance can run mods on.
func modTarget(inst instance.Instance) (loader, gameVersion string, err error) {
	if inst.Minecraft == nil {
		return "", "", fmt.Errorf("instance %q has no Minecraft build", inst.Name)
	}
	switch inst.Minecraft.Publisher {
	case PublisherFabric:
		loader = LoaderFabric
	case PublisherForge:
		loader = LoaderForge
	case PublisherNeoForge:
		loader = LoaderNeoForge
	default:
		return "", "", fmt.Errorf("a %s server has no mods: create it with fabric, forge or neoforge",
			inst.Minecraft.Publisher)
	}
	return loader, inst.Minecraft.Version, nil
}

// source returns the index, falling back to the public Modrinth.
func (r Runner) source() Source {
	if r.Source != nil {
		return r.Source
	}
	return NewModrinth()
}

// InstalledMods reads the jars the server loads and their compatibility.
func (r Runner) InstalledMods(ctx context.Context, inst instance.Instance, offline bool) ([]game.ModFile, error) {
	loader, gameVersion, err := modTarget(inst)
	if err != nil {
		return nil, err
	}
	mods, err := ScanDir(modsPath(inst))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	if !offline {
		// A failed lookup never hides the jars; the side just stays unknown.
		if index, ok := r.source().(ModIndex); ok {
			_, _ = Identify(ctx, mods, index)
		}
	}

	missing := Missing(mods)
	files := make([]game.ModFile, 0, len(mods))
	for _, mod := range mods {
		side, _ := mod.Sides()
		files = append(files, game.ModFile{
			File:    mod.File,
			ID:      mod.ID,
			Name:    modName(mod),
			Version: mod.Version,
			Side:    side,
			Status:  modStatus(mod, loader, gameVersion, missing),
		})
	}
	return files, nil
}

// modName is the name a person reads, never empty.
func modName(mod Mod) string {
	switch {
	case mod.Name != "":
		return mod.Name
	case mod.ID != "":
		return mod.ID
	default:
		return mod.File
	}
}

// modStatus is the first reason the server would not load this jar.
func modStatus(mod Mod, loader, gameVersion string, missing map[string][]string) string {
	if mod.Problem != "" {
		return mod.Problem
	}
	for _, issue := range mod.Check(Target{Game: gameVersion, Kind: loader}) {
		if issue.Fatal {
			return issue.Text
		}
	}
	if ids := missing[mod.ID]; len(ids) > 0 {
		return "missing: " + strings.Join(ids, ", ")
	}
	return "ok"
}

// InstallMod adds one mod and the projects it requires. ref is a slug, a
// project id, a project URL or the path of a jar the user already downloaded.
func (r Runner) InstallMod(ctx context.Context, inst instance.Instance, ref, version string) (game.ModInstall, error) {
	loader, gameVersion, err := modTarget(inst)
	if err != nil {
		return game.ModInstall{}, err
	}
	dir := modsPath(inst)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return game.ModInstall{}, fmt.Errorf("create the mods folder: %w", err)
	}
	if info, err := os.Stat(ref); err == nil && !info.IsDir() && strings.EqualFold(filepath.Ext(ref), ".jar") {
		return installLocalMod(dir, ref, loader, gameVersion)
	}

	source := r.source()
	release, err := source.Release(ctx, ref, Filter{Game: gameVersion, Loader: loader, Version: version})
	if err != nil {
		return game.ModInstall{}, err
	}
	state := newModInstallState(ctx, dir, source, loader, gameVersion)
	if err := state.add(ctx, release); err != nil {
		return game.ModInstall{}, err
	}

	// The requested mod is added after its dependencies, so it is last.
	dependencies := state.installed
	if len(dependencies) > 0 {
		dependencies = dependencies[:len(dependencies)-1]
	}
	return game.ModInstall{
		File:         filepath.Base(release.File),
		Name:         release.Name,
		Version:      release.Version,
		Dependencies: dependencies,
		Replaced:     state.replaced,
		Note:         strings.Join(state.notes, "; "),
	}, nil
}

// modInstallState carries what one add has already seen and replaced.
type modInstallState struct {
	source    Source
	dir       string
	loader    string
	game      string
	seen      map[string]bool
	existing  []Mod
	projects  map[string]string
	installs  int
	replaced  []string
	installed []string
	notes     []string
}

// newModInstallState scans the folder once and identifies it when it can, so a
// dependency already present is not downloaded twice.
func newModInstallState(ctx context.Context, dir string, source Source, loader, gameVersion string) *modInstallState {
	existing, _ := ScanDir(dir)
	projects := make(map[string]string)
	if index, ok := source.(ModIndex); ok {
		_, _ = Identify(ctx, existing, index)
	}
	for _, mod := range existing {
		if mod.Remote != nil && mod.Remote.Project != "" {
			projects[mod.File] = mod.Remote.Project
		}
	}
	return &modInstallState{
		source:   source,
		dir:      dir,
		loader:   loader,
		game:     gameVersion,
		seen:     make(map[string]bool),
		existing: existing,
		projects: projects,
	}
}

// add installs one release after its required projects.
func (s *modInstallState) add(ctx context.Context, release Release) error {
	if release.Project == "" {
		return fmt.Errorf("%s has no project id", release.Name)
	}
	if s.seen[release.Project] {
		return nil
	}
	s.seen[release.Project] = true
	if s.installs >= maxModInstalls {
		return fmt.Errorf("this add needs more than %d downloads; install the dependencies by hand", maxModInstalls)
	}
	if note, err := releaseSideNote(release); err != nil {
		return err
	} else if note != "" {
		s.notes = append(s.notes, release.Name+": "+note)
	}

	for _, dep := range release.Dependencies {
		switch dep.Kind {
		case DepRequired:
			// A dependency the chosen mod explicitly requires may only ship a
			// beta; refusing it would make the mod impossible to install.
			dependency, err := s.source.Release(ctx, dep.ProjectID, Filter{Game: s.game, Loader: s.loader, Any: true})
			if err != nil {
				return fmt.Errorf("resolve %s required by %s: %w", dep.ProjectID, release.Name, err)
			}
			if err := s.add(ctx, dependency); err != nil {
				return err
			}
		case DepIncompatible:
			return fmt.Errorf("%s is incompatible with %s", dep.ProjectID, release.Name)
		case DepOptional:
			s.notes = append(s.notes, "optional: "+s.dependencyName(ctx, dep.ProjectID))
		case DepEmbedded:
			// The jar already carries it.
		}
	}

	name := filepath.Base(release.File)
	if !strings.EqualFold(filepath.Ext(name), ".jar") {
		return fmt.Errorf("%s %s publishes no jar file", release.Name, release.Version)
	}
	staging := filepath.Join(s.dir, ".staging-"+name)
	defer func() { _ = os.Remove(staging) }()
	if err := s.source.Download(ctx, release, staging); err != nil {
		return err
	}
	mod, err := ReadMod(staging)
	if err != nil {
		return fmt.Errorf("%s is not a mod: %w", name, err)
	}
	if mod.Loader != "" && mod.Loader != s.loader {
		return fmt.Errorf("%s is a %s mod, this server runs %s", name, loaderName(mod.Loader), loaderName(s.loader))
	}
	if mod.ID == "" {
		return fmt.Errorf("%s declares no mod id", name)
	}
	replaced, err := s.place(staging, name, mod.ID, release.Project)
	if err != nil {
		return err
	}
	s.replaced = append(s.replaced, replaced...)
	s.installs++
	s.installed = append(s.installed, release.Name+" "+release.Version)
	return nil
}

// dependencyName is the friendly name of an optional project, falling back to
// its id when the index cannot answer.
func (s *modInstallState) dependencyName(ctx context.Context, id string) string {
	if namer, ok := s.source.(ProjectNamer); ok {
		if name, err := namer.ProjectName(ctx, id); err == nil && name != "" {
			return name
		}
	}
	return id
}

// releaseSideNote refuses a client-only project and reports an unknown side.
func releaseSideNote(release Release) (string, error) {
	switch release.Side {
	case SideClient:
		return "", fmt.Errorf("%s is client-only and a server does not load it", release.Name)
	case SideUnknown:
		return "the index declares no side", nil
	default:
		return "", nil
	}
}

// place renames the verified staging jar into the folder and drops the older
// jars of the same mod, so a replacement never leaves two versions behind.
func (s *modInstallState) place(staging, name, modID, project string) ([]string, error) {
	for _, old := range s.existing {
		if old.File == name && old.ID != "" && old.ID != modID {
			return nil, fmt.Errorf("%s already belongs to mod %q", name, old.ID)
		}
	}
	if err := os.Rename(staging, filepath.Join(s.dir, name)); err != nil {
		return nil, fmt.Errorf("install %s: %w", name, err)
	}

	var replaced []string
	kept := s.existing[:0]
	for _, old := range s.existing {
		if old.File == name {
			continue
		}
		sameID := modID != "" && old.ID == modID
		sameProject := project != "" && s.projects[old.File] == project
		if !sameID && !sameProject {
			kept = append(kept, old)
			continue
		}
		if err := os.Remove(filepath.Join(s.dir, old.File)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return replaced, fmt.Errorf("remove old %s: %w", old.File, err)
		}
		replaced = append(replaced, old.File)
		delete(s.projects, old.File)
	}
	s.existing = append(kept, Mod{File: name, ID: modID})
	if project != "" {
		s.projects[name] = project
	}
	return replaced, nil
}

// installLocalMod copies a jar the user already has into the mods folder.
func installLocalMod(dir, path, loader, gameVersion string) (game.ModInstall, error) {
	base := filepath.Base(path)
	mod, err := ReadMod(path)
	if err != nil {
		return game.ModInstall{}, fmt.Errorf("%s is not a mod: %w", base, err)
	}
	if mod.Loader != "" && mod.Loader != loader {
		return game.ModInstall{}, fmt.Errorf("%s is a %s mod, this server runs %s", base, loaderName(mod.Loader), loaderName(loader))
	}
	for _, issue := range mod.Check(Target{Game: gameVersion, Kind: loader}) {
		if issue.Fatal {
			return game.ModInstall{}, fmt.Errorf("%s %s", base, issue.Text)
		}
	}
	side, _ := mod.Sides()
	if side == SideClient {
		return game.ModInstall{}, fmt.Errorf("%s is client-only and a server does not load it", base)
	}
	if mod.ID == "" {
		return game.ModInstall{}, fmt.Errorf("%s declares no mod id", base)
	}

	state := &modInstallState{dir: dir, loader: loader, game: gameVersion}
	// Read the folder before the staging jar exists, or the copy would see
	// itself and report a replacement that never happened.
	state.existing, _ = ScanDir(dir)
	staging := filepath.Join(dir, ".staging-"+base)
	defer func() { _ = os.Remove(staging) }()
	if err := copyModFile(path, staging); err != nil {
		return game.ModInstall{}, err
	}
	replaced, err := state.place(staging, base, mod.ID, "")
	if err != nil {
		return game.ModInstall{}, err
	}

	note := ""
	if side == SideUnknown {
		note = "the jar declares no side"
	}
	return game.ModInstall{
		File:     base,
		Name:     modName(mod),
		Version:  mod.Version,
		Replaced: replaced,
		Note:     note,
	}, nil
}

// copyModFile streams a local jar into the folder, so a huge file is never read
// into memory, and renames it only when the copy is complete.
func copyModFile(source, target string) error {
	in, err := os.Open(source)
	if err != nil {
		return fmt.Errorf("read %s: %w", source, err)
	}
	defer func() { _ = in.Close() }()

	tmp, err := os.CreateTemp(filepath.Dir(target), ".mod-*")
	if err != nil {
		return fmt.Errorf("create a temporary mod: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()

	if _, err := io.Copy(tmp, in); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("copy %s: %w", source, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close the temporary mod: %w", err)
	}
	if err := os.Chmod(name, 0o644); err != nil {
		return fmt.Errorf("chmod the temporary mod: %w", err)
	}
	if err := os.Rename(name, target); err != nil {
		return fmt.Errorf("install %s: %w", filepath.Base(target), err)
	}
	return nil
}

// RemoveMod drops one jar by file name, mod id, slug or project URL.
func (r Runner) RemoveMod(ctx context.Context, inst instance.Instance, ref string, offline bool) (string, error) {
	_, _, err := modTarget(inst)
	if err != nil {
		return "", err
	}
	dir := modsPath(inst)
	mods, err := ScanDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("no mods installed in %s", dir)
		}
		return "", err
	}

	base := filepath.Base(strings.TrimSpace(ref))
	for _, mod := range mods {
		if mod.File == base || (mod.ID != "" && mod.ID == ref) {
			if err := os.Remove(filepath.Join(dir, mod.File)); err != nil {
				return "", fmt.Errorf("remove %s: %w", mod.File, err)
			}
			return mod.File, nil
		}
	}

	if !offline {
		if index, ok := r.source().(ModIndex); ok {
			// A failed lookup only means the slug cannot be resolved.
			if _, lookupErr := Identify(ctx, mods, index); lookupErr == nil {
				want := projectRef(ref)
				for _, mod := range mods {
					if mod.Remote == nil {
						continue
					}
					if mod.Remote.Project == want || mod.Remote.Slug == ref {
						if err := os.Remove(filepath.Join(dir, mod.File)); err != nil {
							return "", fmt.Errorf("remove %s: %w", mod.File, err)
						}
						return mod.File, nil
					}
				}
			}
		}
	}

	ids := make([]string, 0, len(mods))
	for _, mod := range mods {
		ids = append(ids, modName(mod))
	}
	return "", fmt.Errorf("%q is not installed (mods: %s)", ref, strings.Join(ids, ", "))
}

// FindMods searches the index for the mods this server can run.
func (r Runner) FindMods(ctx context.Context, inst instance.Instance, query string, limit int) ([]game.ModChoice, error) {
	loader, gameVersion, err := modTarget(inst)
	if err != nil {
		return nil, err
	}
	choices, err := r.source().Search(ctx, query, Filter{Game: gameVersion, Loader: loader}, limit)
	if err != nil {
		return nil, err
	}
	out := make([]game.ModChoice, 0, len(choices))
	for _, choice := range choices {
		out = append(out, game.ModChoice{
			Slug:      choice.Slug,
			Name:      choice.Title,
			Side:      choice.Side,
			Downloads: choice.Downloads,
		})
	}
	return out, nil
}

// OutdatedMods compares every installed jar with the newest build Modrinth
// publishes for this server. It is read-only: it never downloads or deletes.
// One request per mod is enough (the version list carries every channel), and
// four run at a time, so a normal pack is answered in about a second.
func (r Runner) OutdatedMods(ctx context.Context, inst instance.Instance) ([]game.ModUpdate, error) {
	loader, gameVersion, err := modTarget(inst)
	if err != nil {
		return nil, err
	}
	mods, err := ScanDir(modsPath(inst))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	source := r.source()
	index, ok := source.(ModIndex)
	if !ok {
		return nil, fmt.Errorf("the mod index cannot identify the installed jars")
	}
	if _, err := Identify(ctx, mods, index); err != nil {
		return nil, fmt.Errorf("identify the installed mods: %w", err)
	}
	history, ok := source.(ReleaseHistory)
	if !ok {
		return nil, fmt.Errorf("the mod index has no release history")
	}

	filter := Filter{Game: gameVersion, Loader: loader}
	updates := make([]game.ModUpdate, len(mods))
	const workers = 4
	sem := make(chan struct{}, workers)
	var wait sync.WaitGroup
	for i := range mods {
		mod := mods[i]
		updates[i] = game.ModUpdate{
			File:    mod.File,
			Name:    modName(mod),
			Current: mod.Version,
			Status:  "not on Modrinth",
		}
		if mod.Remote == nil {
			continue
		}
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			updates[index] = compareMod(ctx, history, mod, filter)
		}(i)
	}
	wait.Wait()
	return updates, nil
}

// compareMod is the read-only comparison of one jar with its published builds.
func compareMod(ctx context.Context, history ReleaseHistory, mod Mod, filter Filter) game.ModUpdate {
	update := game.ModUpdate{
		File:    mod.File,
		Name:    modName(mod),
		Current: mod.Version,
	}
	notes, err := history.History(ctx, mod.Remote.Project, filter)
	if err != nil {
		update.Status = "check failed"
		return update
	}

	var stable, newest ReleaseNote
	var installedAt time.Time
	for _, note := range notes {
		if note.Channel == "release" && note.Published.After(stable.Published) {
			stable = note
		}
		if newest.Version == "" || note.Published.After(newest.Published) {
			newest = note
		}
		if sameVersion(note.Version, mod.Version) {
			installedAt = note.Published
		}
	}

	switch {
	case sameVersion(stable.Version, mod.Version):
		update.Status = "ok"
		update.Channel = stable.Channel
	case sameVersion(newest.Version, mod.Version):
		update.Status = "ok"
		update.Channel = newest.Channel
	case stable.Version != "" && !installedAt.IsZero() && stable.Published.After(installedAt):
		update.Status = "update"
		update.Latest = stable.Version
		update.Channel = stable.Channel
	case newest.Version != "" && !installedAt.IsZero() && newest.Published.After(installedAt):
		update.Status = "update"
		update.Latest = newest.Version
		update.Channel = newest.Channel
	case stable.Version != "" || newest.Version != "":
		// The installed version is not in the published history, so nothing
		// here can say whether it is older or newer.
		update.Status = "unknown build"
	default:
		update.Status = "no release"
	}
	return update
}

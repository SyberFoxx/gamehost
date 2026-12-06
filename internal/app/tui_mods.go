package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/syberfoxx/gamehost/internal/corekeeper"
	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/games"
	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/tui"
)

// lobbyMods lists the workshop items, the mod ids or the jars of one instance.
func lobbyMods(name string) (tui.Mods, error) {
	_, inst, err := loadInstance(name)
	if err != nil {
		return tui.Mods{}, err
	}

	manager, managerErr := modManager(inst)
	switch {
	case managerErr == nil:
		files, err := manager.InstalledMods(context.Background(), inst, false)
		if err != nil {
			return tui.Mods{}, err
		}
		out := make([]tui.ModFile, 0, len(files))
		for _, file := range files {
			out = append(out, tui.ModFile{
				File:    file.File,
				ID:      file.ID,
				Name:    file.Name,
				Version: file.Version,
				Side:    file.Side,
				Status:  file.Status,
			})
		}

		driver, err := games.Lookup(inst.Game)
		if err != nil {
			return tui.Mods{}, err
		}
		mods := tui.Mods{Folder: true, Files: out}
		_, mods.Search = driver.Runner.(game.ModFinder)
		_, mods.Updates = driver.Runner.(game.ModUpdater)
		_, mods.Import = driver.Runner.(game.PackImporter)
		switch inst.Game {
		case instance.GameMinecraft:
			mods.Versions = true
			mods.AddHint = "a Modrinth slug or URL, or the path of a jar"
		case instance.GameCoreKeeper:
			mods.AddHint = "the path of a mod .zip or a folder with " + corekeeper.ManifestFile
		}
		return mods, nil
	case !errors.Is(managerErr, errNoModManager):
		return tui.Mods{}, managerErr
	}

	mods, err := listMods(inst)
	if err != nil {
		return tui.Mods{}, err
	}
	return tui.Mods{Workshop: mods.Workshop, Enabled: mods.Enabled}, nil
}

// lobbyModAdd adds one mod id, one workshop item or one Minecraft mod.
func lobbyModAdd(name, ref, version string, workshop bool) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}

	manager, managerErr := modManager(inst)
	switch {
	case managerErr == nil:
		if workshop {
			return "", fmt.Errorf("mods add: --workshop is not used by %s", inst.Game)
		}
		release, err := requireStopped(s, inst, "mods add")
		if err != nil {
			return "", err
		}
		defer release()

		result, err := manager.InstallMod(context.Background(), inst, ref, version)
		if err != nil {
			return "", fmt.Errorf("mods add: %w", err)
		}
		text := fmt.Sprintf("added %s -> %s", installLabel(result), result.File)
		if len(result.Dependencies) > 0 {
			text += "\ndependencies: " + strings.Join(result.Dependencies, ", ")
		}
		if len(result.Replaced) > 0 {
			text += "\nreplaced: " + strings.Join(result.Replaced, ", ")
		}
		if result.Note != "" {
			text += "\nnote: " + result.Note
		}
		return text, nil
	case !errors.Is(managerErr, errNoModManager):
		return "", managerErr
	}

	if version != "" {
		return "", fmt.Errorf("mods add: --version is only used by minecraft")
	}
	added, err := addMod(s, inst, ref, workshop)
	if err != nil {
		return "", fmt.Errorf("mods add: %w", err)
	}
	kind := "mod"
	if workshop {
		kind = "workshop item"
	}
	action := "added"
	if !added {
		action = "kept"
	}
	return fmt.Sprintf("%s %s %s on %s", action, kind, ref, inst.Name), nil
}

// lobbyModRemove drops one mod id, one workshop item or one Minecraft jar.
func lobbyModRemove(name, ref string, workshop bool) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}

	manager, managerErr := modManager(inst)
	switch {
	case managerErr == nil:
		if workshop {
			return "", fmt.Errorf("mods remove: --workshop is not used by %s", inst.Game)
		}
		release, err := requireStopped(s, inst, "mods remove")
		if err != nil {
			return "", err
		}
		defer release()

		removed, err := manager.RemoveMod(context.Background(), inst, ref, false)
		if err != nil {
			return "", fmt.Errorf("mods remove: %w", err)
		}
		return fmt.Sprintf("removed %s from %s", removed, inst.Name), nil
	case !errors.Is(managerErr, errNoModManager):
		return "", managerErr
	}

	if err := removeMod(s, inst, ref, workshop); err != nil {
		return "", fmt.Errorf("mods remove: %w", err)
	}
	kind := "mod"
	if workshop {
		kind = "workshop item"
	}
	return fmt.Sprintf("removed %s %s from %s", kind, ref, inst.Name), nil
}

// lobbyModOutdated compares the installed jars with the published builds.
func lobbyModOutdated(name string) ([]tui.ModUpdate, error) {
	_, inst, err := loadInstance(name)
	if err != nil {
		return nil, err
	}
	updater, err := modUpdater(inst)
	if err != nil {
		return nil, err
	}
	updates, err := updater.OutdatedMods(context.Background(), inst)
	if err != nil {
		return nil, err
	}
	out := make([]tui.ModUpdate, 0, len(updates))
	for _, update := range updates {
		out = append(out, tui.ModUpdate{
			File:    update.File,
			Name:    update.Name,
			Current: update.Current,
			Latest:  update.Latest,
			Channel: update.Channel,
			Status:  update.Status,
		})
	}
	return out, nil
}

// lobbyModImport installs one .mrpack into the instance.
func lobbyModImport(name, path string) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	importer, err := packImporter(inst)
	if err != nil {
		return "", err
	}
	release, err := requireStopped(s, inst, "mods import")
	if err != nil {
		return "", err
	}
	defer release()

	result, err := importer.ImportPack(context.Background(), inst, path)
	if err != nil {
		return "", err
	}
	text := fmt.Sprintf("imported %d mods, skipped %d, overrides %d into %s",
		len(result.Installed), len(result.Skipped), len(result.Overrides), inst.Name)
	if len(result.Failed) > 0 {
		return text, fmt.Errorf("%d files failed: %s", len(result.Failed), strings.Join(result.Failed, "; "))
	}
	return text, nil
}

// lobbyModSearch asks Modrinth for the mods this instance can run.
func lobbyModSearch(name, query string) ([]tui.ModChoice, error) {
	_, inst, err := loadInstance(name)
	if err != nil {
		return nil, err
	}
	finder, err := modFinder(inst)
	if err != nil {
		return nil, err
	}
	choices, err := finder.FindMods(context.Background(), inst, query, 10)
	if err != nil {
		return nil, err
	}
	out := make([]tui.ModChoice, 0, len(choices))
	for _, choice := range choices {
		out = append(out, tui.ModChoice{
			Slug:      choice.Slug,
			Name:      choice.Name,
			Side:      choice.Side,
			Downloads: choice.Downloads,
		})
	}
	return out, nil
}

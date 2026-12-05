package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"sort"
	"strconv"
	"strings"

	"github.com/syberfoxx/gamehost/internal/games"
	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/minecraft"
	"github.com/syberfoxx/gamehost/internal/process"
	"github.com/syberfoxx/gamehost/internal/store"
	"github.com/syberfoxx/gamehost/internal/tui"
)

// lobbyItems resolves every instance for the lobby.
func lobbyItems() ([]tui.Item, error) {
	s, err := openStore()
	if err != nil {
		return nil, err
	}

	instances, err := s.List()
	if err != nil {
		return nil, err
	}

	items := make([]tui.Item, 0, len(instances))
	for _, inst := range instances {
		item, err := lobbyItem(s, inst)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// lobbyItem resolves one instance, reconciling the stored phase with the
// liveness of its process exactly like the status command does.
func lobbyItem(s *store.Store, inst instance.Instance) (tui.Item, error) {
	state, err := s.LoadState(inst.Name)
	if err != nil {
		return tui.Item{}, err
	}

	live := process.Alive(state.PID)
	state = state.Resolve(live)

	item := tui.Item{
		Name:        inst.Name,
		Game:        inst.Game,
		Phase:       string(state.Phase),
		BackupEvery: inst.Backup.Every,
		BackupKeep:  inst.Backup.Retention(),
	}
	if driver, err := games.Lookup(inst.Game); err == nil {
		if driver.Label != "" {
			item.Game = driver.Label
		}
		// The live session id only exists once the server wrote it; the state
		// keeps the last one, the same fallback status uses.
		label, value := driver.Runner.Join(inst)
		if value == "" {
			value = state.GameID
		}
		if value == "" {
			value = "(set on first start)"
		}
		item.JoinLabel, item.JoinValue = label, value
	}
	if state.Running() && live {
		item.PID = state.PID
		item.StartedAt = state.StartedAt
	}
	return item, nil
}

// lobbyShow returns the read-only detail of one instance.
func lobbyShow(name string) (tui.Detail, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return tui.Detail{}, err
	}
	return lobbyDetail(s, inst)
}

// lobbyDetail builds the detail DTO from a loaded instance.
func lobbyDetail(s *store.Store, inst instance.Instance) (tui.Detail, error) {
	item, err := lobbyItem(s, inst)
	if err != nil {
		return tui.Detail{}, err
	}
	return tui.Detail{
		Item: item,
		Rows: instanceRows(inst),
		Path: s.Layout(inst.Name).Root,
	}, nil
}

// lobbyCreate writes a new instance from the wizard values.
func lobbyCreate(settings tui.Settings) (tui.Detail, error) {
	opts, err := createOptions(settings)
	if err != nil {
		return tui.Detail{}, err
	}
	if opts.Game == instance.GameMinecraft && isModLoader(opts.MinecraftPublisher) {
		if opts.MinecraftLoader == "" {
			// Same deal as Java: without a loader the instance cannot validate.
			if loader, err := (catalogSource{}).Loader(context.Background(), opts.MinecraftPublisher, opts.MinecraftVersion); err == nil {
				opts.MinecraftLoader = loader
			}
		} else if err := checkLoaderBuild(context.Background(), catalogSource{},
			opts.MinecraftPublisher, opts.MinecraftVersion, opts.MinecraftLoader); err != nil && errors.Is(err, ErrUsage) {
			// An unreadable catalog is not a refusal; the install will fail on
			// its own if the build is wrong.
			return tui.Detail{}, err
		}
	}
	if opts.Game == instance.GameMinecraft && opts.MinecraftJava == 0 {
		// The Java major only decides which runtime the launch picks; when the
		// catalog cannot answer, the launch uses the java on PATH.
		if java, err := (catalogSource{}).Java(context.Background(), opts.MinecraftVersion); err == nil {
			opts.MinecraftJava = java
		}
	}
	inst, err := createInstance(settings.Name, opts)
	if err != nil {
		return tui.Detail{}, err
	}
	s, err := openStore()
	if err != nil {
		return tui.Detail{}, err
	}
	return lobbyDetail(s, inst)
}

// lobbyConfig returns the editable settings of one instance.
func lobbyConfig(name string) (tui.Settings, error) {
	_, inst, err := loadInstance(name)
	if err != nil {
		return tui.Settings{}, err
	}
	return settingsOf(inst), nil
}

// lobbyUpdate saves the edited settings of one instance.
func lobbyUpdate(name string, change tui.Settings) (tui.Detail, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return tui.Detail{}, err
	}

	opts, err := updateOptions(inst, change)
	if err != nil {
		return tui.Detail{}, err
	}

	// The launch flags are read at start, so a change to them needs the server
	// stopped. The schedule applies live, and the heap, the autosave, the
	// player limit and the join password only need a restart of a server that
	// is already up.
	restart := opts.Memory != inst.Memory || opts.AutosaveMinutes != inst.AutosaveMinutes ||
		opts.MaxPlayers != inst.MaxPlayers || opts.Password != inst.Network.Password
	if launchSettingsChanged(inst, opts) {
		release, err := requireStopped(s, inst, "config")
		if err != nil {
			return tui.Detail{}, err
		}
		defer release()
	} else if restart {
		state, err := s.LoadState(inst.Name)
		if err != nil {
			return tui.Detail{}, err
		}
		if state.Running() && process.Alive(state.PID) {
			if err := validateRuntime(inst.Game, inst.Name, opts); err != nil {
				return tui.Detail{}, err
			}
		} else {
			restart = false
		}
	}

	updated, err := applySettings(s, inst, opts)
	if err != nil {
		return tui.Detail{}, err
	}
	if restart {
		if err := restartInstance(s, inst, updated, io.Discard); err != nil {
			return tui.Detail{}, err
		}
	}
	return lobbyDetail(s, updated)
}

// launchSettingsChanged reports whether an edit touches a value the server
// only reads at start.
func launchSettingsChanged(inst instance.Instance, opts instance.Options) bool {
	// Project Zomboid keeps the player limit and the join password in its ini,
	// which the driver rewrites before a launch: changing them is a restart,
	// not a stop.
	players := opts.MaxPlayers != inst.MaxPlayers
	password := opts.Password != inst.Network.Password
	if inst.Game == instance.GameProjectZomboid {
		players, password = false, false
	}
	return opts.WorldName != inst.World.Name ||
		opts.Seed != inst.World.Seed ||
		opts.Mode != inst.World.Mode ||
		players ||
		opts.Port != inst.Network.Port ||
		opts.UDPPort != inst.Network.UDPPort ||
		password ||
		opts.AdminPassword != inst.AdminPassword ||
		opts.GameID != inst.GameID ||
		opts.ClusterToken != inst.ClusterToken ||
		opts.Offline != (inst.Network.Mode == instance.NetworkOffline) ||
		opts.Caves != inst.Caves
}

// lobbyConfigure saves the backup schedule while the server keeps running.
func lobbyConfigure(name, every string, keep int) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	parsed, err := parseBackupEvery(every)
	if err != nil {
		return "", err
	}
	opts := optionsOf(inst)
	opts.BackupEvery = parsed
	opts.BackupKeep = keep
	if parsed == "" {
		opts.BackupKeep = 0
	}
	updated, err := applySettings(s, inst, opts)
	if err != nil {
		return "", err
	}
	return "backup schedule saved for " + updated.Name, nil
}

// createOptions parses the wizard values with the rules of `create`.
func createOptions(settings tui.Settings) (instance.Options, error) {
	switch settings.Game {
	case instance.GameCoreKeeper:
		return coreKeeperOptions(settings, instance.Options{Game: instance.GameCoreKeeper})
	case instance.GameProjectZomboid:
		return projectZomboidOptions(settings, instance.Options{Game: instance.GameProjectZomboid})
	case instance.GameDontStarveTogether:
		return dontStarveTogetherOptions(settings, instance.Options{Game: instance.GameDontStarveTogether})
	case instance.GameMinecraft:
		return minecraftOptions(settings, instance.Options{Game: instance.GameMinecraft}, true)
	default:
		return instance.Options{}, fmt.Errorf("create: unknown game %q: %w", settings.Game, ErrUsage)
	}
}

// updateOptions starts from the stored options so the directories and every
// field the form does not show survive the save.
func updateOptions(inst instance.Instance, settings tui.Settings) (instance.Options, error) {
	switch inst.Game {
	case instance.GameCoreKeeper:
		return coreKeeperOptions(settings, optionsOf(inst))
	case instance.GameProjectZomboid:
		return projectZomboidOptions(settings, optionsOf(inst))
	case instance.GameDontStarveTogether:
		return dontStarveTogetherOptions(settings, optionsOf(inst))
	case instance.GameMinecraft:
		// The build is chosen once; editing keeps the stored publisher and version.
		return minecraftOptions(settings, optionsOf(inst), false)
	default:
		return instance.Options{}, fmt.Errorf("config: unknown game %q: %w", inst.Game, ErrUsage)
	}
}

// lobbyVersions lists the releases of one Minecraft build for the wizard.
func lobbyVersions(publisher string) ([]string, error) {
	versions, err := catalogSource{}.List(context.Background(), publisher)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(versions))
	for _, version := range versions {
		if version.Channel == minecraft.ChannelRelease {
			ids = append(ids, version.ID)
		}
	}
	return ids, nil
}

// minecraftOptions fills the Minecraft half of an instance. A fresh instance
// takes the build from the form; an edit keeps the stored one, because the jar
// and the world were generated with it.
func minecraftOptions(settings tui.Settings, opts instance.Options, fresh bool) (instance.Options, error) {
	if fresh {
		version := strings.TrimSpace(settings.MinecraftVersion)
		if version == "" {
			return instance.Options{}, fmt.Errorf("pick a Minecraft version (the catalog may be offline): %w", ErrUsage)
		}
		publisher := strings.TrimSpace(settings.MinecraftPublisher)
		if publisher == "" {
			publisher = minecraft.PublisherPaper
		}
		opts.MinecraftPublisher = publisher
		opts.MinecraftVersion = version
		opts.MinecraftLoader = strings.TrimSpace(settings.MinecraftLoader)
		opts.EULA = settings.EULA == "yes"
		opts.MinecraftOnlineMode = settings.OnlineMode != "no"
	} else {
		props := maps.Clone(opts.MinecraftProperties)
		if props == nil {
			props = map[string]string{}
		}
		setProperty(props, "motd", strings.TrimSpace(settings.Motd))
		setProperty(props, "difficulty", strings.TrimSpace(settings.Difficulty))
		setProperty(props, "view-distance", strings.TrimSpace(settings.ViewDistance))
		setProperty(props, "simulation-distance", strings.TrimSpace(settings.SimulationDistance))
		if len(props) == 0 {
			props = nil
		}
		opts.MinecraftProperties = props
		opts.MinecraftOnlineMode = settings.OnlineMode != "no"
	}

	players, err := parseInt("max players", settings.MaxPlayers)
	if err != nil {
		return instance.Options{}, err
	}
	port, err := parseInt("port", settings.Port)
	if err != nil {
		return instance.Options{}, err
	}
	opts.MaxPlayers = players
	opts.Port = port
	opts.Memory = settings.Memory
	return opts, nil
}

// coreKeeperOptions fills the Core Keeper half of an instance.
func coreKeeperOptions(settings tui.Settings, opts instance.Options) (instance.Options, error) {
	players, err := parseInt("max players", settings.MaxPlayers)
	if err != nil {
		return instance.Options{}, err
	}
	port, err := parseInt("port", settings.Port)
	if err != nil {
		return instance.Options{}, err
	}
	mode := strings.TrimSpace(settings.Mode)
	if mode == "" {
		mode = string(instance.ModeNormal)
	}
	worldMode, err := instance.ParseMode(mode)
	if err != nil {
		return instance.Options{}, err
	}
	every, err := parseBackupEvery(settings.BackupEvery)
	if err != nil {
		return instance.Options{}, err
	}
	keep, err := parseInt("backup keep", settings.BackupKeep)
	if err != nil {
		return instance.Options{}, err
	}

	opts.Game = instance.GameCoreKeeper
	opts.WorldName = settings.WorldName
	opts.Seed = settings.Seed
	opts.Mode = worldMode
	opts.MaxPlayers = players
	opts.Port = port
	opts.Password = settings.Password
	opts.GameID = settings.GameID
	opts.BackupEvery = every
	opts.BackupKeep = keep
	return opts, nil
}

// projectZomboidOptions fills the Project Zomboid half of an instance.
func projectZomboidOptions(settings tui.Settings, opts instance.Options) (instance.Options, error) {
	port, err := parseInt("port", settings.Port)
	if err != nil {
		return instance.Options{}, err
	}
	udp, err := parseInt("direct port", settings.UDPPort)
	if err != nil {
		return instance.Options{}, err
	}
	every, err := parseBackupEvery(settings.BackupEvery)
	if err != nil {
		return instance.Options{}, err
	}
	keep, err := parseInt("backup keep", settings.BackupKeep)
	if err != nil {
		return instance.Options{}, err
	}

	players, err := parseInt("max players", settings.MaxPlayers)
	if err != nil {
		return instance.Options{}, err
	}

	opts.Game = instance.GameProjectZomboid
	opts.WorldName = settings.WorldName
	opts.MaxPlayers = players
	opts.Port = port
	opts.UDPPort = udp
	opts.Password = settings.Password
	opts.AdminPassword = settings.AdminPassword
	opts.Memory = settings.Memory
	opts.AutosaveMinutes, err = parseInt("autosave", settings.AutosaveMinutes)
	if err != nil {
		return instance.Options{}, err
	}
	opts.BackupEvery = every
	opts.BackupKeep = keep
	return opts, nil
}

// dontStarveTogetherOptions fills the cluster half of an instance.
func dontStarveTogetherOptions(settings tui.Settings, opts instance.Options) (instance.Options, error) {
	players, err := parseInt("max players", settings.MaxPlayers)
	if err != nil {
		return instance.Options{}, err
	}
	port, err := parseInt("port", settings.Port)
	if err != nil {
		return instance.Options{}, err
	}
	every, err := parseBackupEvery(settings.BackupEvery)
	if err != nil {
		return instance.Options{}, err
	}
	keep, err := parseInt("backup keep", settings.BackupKeep)
	if err != nil {
		return instance.Options{}, err
	}

	opts.Game = instance.GameDontStarveTogether
	opts.WorldName = settings.WorldName
	opts.MaxPlayers = players
	opts.Port = port
	opts.Offline = strings.TrimSpace(settings.Network) == instance.NetworkOffline
	opts.ClusterToken = strings.TrimSpace(settings.ClusterToken)
	// An empty value means no: the form sends "no" explicitly, but an old
	// settings file has no caves key at all.
	opts.Caves = strings.TrimSpace(settings.Caves) == "yes"
	opts.BackupEvery = every
	opts.BackupKeep = keep
	return opts, nil
}

// parseInt accepts an empty value as zero, which is how the flags treat it.
func parseInt(field, value string) (int, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, nil
	}
	number, err := strconv.Atoi(value)
	if err != nil {
		return 0, fmt.Errorf("%s %q is not a number: %w", field, value, ErrUsage)
	}
	return number, nil
}

// settingsOf turns an instance into the editable settings DTO.
func settingsOf(inst instance.Instance) tui.Settings {
	return tui.Settings{
		Game:               inst.Game,
		Name:               inst.Name,
		WorldName:          inst.World.Name,
		Seed:               inst.World.Seed,
		Mode:               string(inst.World.Mode),
		MaxPlayers:         intOrEmpty(inst.MaxPlayers),
		Port:               strconv.Itoa(inst.Network.Port),
		UDPPort:            strconv.Itoa(inst.Network.UDPPort),
		Password:           inst.Network.Password,
		AdminPassword:      inst.AdminPassword,
		Memory:             inst.Memory,
		AutosaveMinutes:    intOrEmpty(inst.AutosaveMinutes),
		GameID:             inst.GameID,
		Network:            inst.Network.Mode,
		ClusterToken:       inst.ClusterToken,
		Caves:              yesNo(inst.Caves),
		MinecraftPublisher: minecraftPublisher(inst),
		MinecraftVersion:   minecraftVersion(inst),
		EULA:               minecraftEULA(inst),
		OnlineMode:         minecraftOnlineMode(inst),
		Motd:               propertyValue(inst, "motd"),
		Difficulty:         propertyValue(inst, "difficulty"),
		ViewDistance:       propertyValue(inst, "view-distance"),
		SimulationDistance: propertyValue(inst, "simulation-distance"),
		BackupEvery:        inst.Backup.Every,
		BackupKeep:         strconv.Itoa(inst.Backup.Keep),
	}
}

// propertyValue returns one stored server.properties key.
func propertyValue(inst instance.Instance, key string) string {
	if inst.Minecraft == nil {
		return ""
	}
	return inst.Minecraft.Properties[key]
}

// setProperty stores one key, dropping it when the form left it empty.
func setProperty(props map[string]string, key, value string) {
	if value == "" {
		delete(props, key)
		return
	}
	props[key] = value
}

// minecraftPublisher returns the stored build, empty for other games.
func minecraftPublisher(inst instance.Instance) string {
	if inst.Minecraft == nil {
		return ""
	}
	return inst.Minecraft.Publisher
}

// minecraftVersion returns the stored version, empty for other games.
func minecraftVersion(inst instance.Instance) string {
	if inst.Minecraft == nil {
		return ""
	}
	return inst.Minecraft.Version
}

// minecraftEULA reports the licence as the form spells answers.
func minecraftEULA(inst instance.Instance) string {
	if inst.Minecraft == nil {
		return ""
	}
	return yesNo(inst.Minecraft.EULA)
}

// minecraftOnlineMode reports the premium switch as the form spells answers.
func minecraftOnlineMode(inst instance.Instance) string {
	if inst.Minecraft == nil || inst.Minecraft.OnlineMode {
		return "yes"
	}
	return "no"
}

// lobbyScanFolder reads a folder of mods for the lobby.
func lobbyScanFolder(settings tui.ScanSettings) (tui.FolderReport, error) {
	mods, err := minecraft.ScanDir(settings.Folder)
	if err != nil {
		return tui.FolderReport{}, err
	}

	footer := "sides come from the jars"
	if needsModrinthForSides(mods) {
		footer = "these manifests declare no side: without Modrinth every mod stays unknown"
	}
	if !settings.Offline {
		matched, err := minecraft.Identify(context.Background(), mods, minecraft.NewModrinth())
		if err != nil {
			footer = "Modrinth was not reachable, so the sides come from the jars"
			if needsModrinthForSides(mods) {
				footer = "Modrinth was not reachable and these manifests declare no side"
			}
		} else {
			footer = fmt.Sprintf("checked %d of %d jars against Modrinth", matched, len(mods))
		}
	}

	target := minecraft.Target{
		Game: settings.Game, Loader: settings.Loader, Kind: settings.Publisher, Java: settings.Java,
	}
	rows := make([][2]string, 0, len(mods))
	report := tui.FolderReport{Total: len(mods)}
	for _, mod := range mods {
		side, _ := mod.Sides()
		if side == minecraft.SideUnknown {
			report.Unknown++
		}
		status := "ok"
		if target.Game != "" {
			for _, issue := range mod.Check(target) {
				if issue.Fatal {
					report.Blocked++
					status = issue.Text
					break
				}
			}
		}
		if mod.Problem != "" && status == "ok" {
			status = mod.Problem
		}
		rows = append(rows, [2]string{mod.Name + " " + mod.Version,
			fmt.Sprintf("%s · %s · %s · %s", mod.ID, side, mod.Source(), status)})
	}

	report.Rows = rows
	report.Notes = modNotes(mods)
	if target.Game != "" {
		if report.Blocked > 0 {
			footer = fmt.Sprintf("checked against Minecraft %s: %d of %d mods cannot run. %s",
				target.Game, report.Blocked, len(mods), footer)
		} else {
			footer = fmt.Sprintf("checked against Minecraft %s: no blockers in %d mods. %s",
				target.Game, len(mods), footer)
		}
	}
	report.Footer = strings.TrimSpace(footer)
	return report, nil
}

// modNotes renders the sections the command prints after the mod rows.
func modNotes(mods []minecraft.Mod) []string {
	var notes []string
	if missing := minecraft.Missing(mods); len(missing) > 0 {
		notes = append(notes, "MISSING DEPENDENCIES")
		ids := make([]string, 0, len(missing))
		for id := range missing {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			notes = append(notes, "  "+id+" needs "+strings.Join(missing[id], ", "))
		}
	}
	if duplicates := minecraft.Duplicates(mods); len(duplicates) > 0 {
		notes = append(notes, "INSTALLED TWICE")
		ids := make([]string, 0, len(duplicates))
		for id := range duplicates {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			notes = append(notes, "  "+id+": "+strings.Join(duplicates[id], ", "))
		}
	}
	return notes
}

// lobbyWritePack writes a pack from the lobby.
func lobbyWritePack(settings tui.PackSettings, keepUnknown bool) (tui.PackOutcome, error) {
	mods, err := minecraft.ScanDir(settings.Folder)
	if err != nil {
		return tui.PackOutcome{}, err
	}
	if _, err := minecraft.Identify(context.Background(), mods, minecraft.NewModrinth()); err != nil {
		// The pack still works: every jar travels inside it.
		_ = err
	}

	selected := minecraft.SelectMods(mods, settings.Include, keepUnknown)
	result, err := minecraft.BuildPack(minecraft.PackRequest{
		Name:        settings.Name,
		Game:        settings.Game,
		Loader:      settings.Loader,
		LoaderKind:  settings.Publisher,
		Format:      settings.Format,
		Include:     settings.Include,
		KeepUnknown: keepUnknown,
		Folder:      settings.Folder,
		OutDir:      settings.Out,
		Mods:        mods,
	})
	if err != nil {
		return tui.PackOutcome{}, err
	}
	return tui.PackOutcome{
		Path:     result.Path,
		Paths:    result.Paths,
		Mods:     result.Mods,
		Embedded: result.Embedded,
		LeftOut:  len(mods) - len(selected),
	}, nil
}

package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"
	"strings"
	"text/tabwriter"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/games"
	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/minecraft"
	"github.com/syberfoxx/gamehost/internal/store"
)

// runMods lists, adds or removes the mods of one instance.
func runMods(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("mods needs a subcommand: list, add or remove: %w", ErrUsage)
	}
	switch args[0] {
	case "list":
		return runModsList(ctx, args[1:], stdout, stderr)
	case "add":
		return runModsAdd(ctx, args[1:], stdout, stderr)
	case "remove":
		return runModsRemove(ctx, args[1:], stdout, stderr)
	case "search":
		return runModsSearch(ctx, args[1:], stdout, stderr)
	case "outdated":
		return runModsOutdated(ctx, args[1:], stdout, stderr)
	case "import":
		return runModsImport(ctx, args[1:], stdout, stderr)
	case "scan":
		return runModsScan(args[1:], stdout, stderr)
	case "pack":
		return runModsPack(ctx, args[1:], stdin, stdout, stderr)
	default:
		return fmt.Errorf("unknown mods subcommand %q (want list, add, remove, search, outdated, import, scan or pack): %w", args[0], ErrUsage)
	}
}

// modStore resolves the mod handler of one game.
func modStore(inst instance.Instance) (game.ModStore, error) {
	driver, err := games.Lookup(inst.Game)
	if err != nil {
		return nil, err
	}
	mods, ok := driver.Runner.(game.ModStore)
	if !ok {
		return nil, fmt.Errorf("%s does not support mods yet", driver.Label)
	}
	return mods, nil
}

// errNoModManager reports a game whose mods are not a folder of jars.
var errNoModManager = errors.New("no folder mods")

// modManager resolves the jar-based mod handler of one game.
func modManager(inst instance.Instance) (game.ModManager, error) {
	driver, err := games.Lookup(inst.Game)
	if err != nil {
		return nil, err
	}
	manager, ok := driver.Runner.(game.ModManager)
	if !ok {
		return nil, errNoModManager
	}
	return manager, nil
}

// modUpdater resolves the update check of one game.
func modUpdater(inst instance.Instance) (game.ModUpdater, error) {
	driver, err := games.Lookup(inst.Game)
	if err != nil {
		return nil, err
	}
	updater, ok := driver.Runner.(game.ModUpdater)
	if !ok {
		return nil, fmt.Errorf("%s has no mod update check", driver.Label)
	}
	return updater, nil
}

// modFinder resolves the index search of one game.
func modFinder(inst instance.Instance) (game.ModFinder, error) {
	driver, err := games.Lookup(inst.Game)
	if err != nil {
		return nil, err
	}
	finder, ok := driver.Runner.(game.ModFinder)
	if !ok {
		return nil, fmt.Errorf("%s has no mod search", driver.Label)
	}
	return finder, nil
}

// runModsList prints the workshop items and the enabled mods.
func runModsList(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods list", stderr)
	offline := fs.Bool("offline", false, "do not ask Modrinth, so the side comes from the jars")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("mods list needs exactly one instance name: %w", ErrUsage)
	}

	_, inst, err := loadInstance(fs.Arg(0))
	if err != nil {
		return err
	}
	manager, managerErr := modManager(inst)
	switch {
	case managerErr == nil:
		files, err := manager.InstalledMods(ctx, inst, *offline)
		if err != nil {
			return err
		}
		return writeModFiles(stdout, files)
	case !errors.Is(managerErr, errNoModManager):
		return managerErr
	}

	mods, err := listMods(inst)
	if err != nil {
		return err
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "WORKSHOP ITEMS")
	if len(mods.Workshop) == 0 {
		fmt.Fprintln(tw, "  (none)")
	}
	for _, id := range mods.Workshop {
		fmt.Fprintf(tw, "  %s\n", id)
	}
	fmt.Fprintln(tw, "MODS")
	if len(mods.Enabled) == 0 {
		fmt.Fprintln(tw, "  (none)")
	}
	for _, id := range mods.Enabled {
		fmt.Fprintf(tw, "  %s\n", id)
	}
	return tw.Flush()
}

// writeModFiles prints the jars one server loads.
func writeModFiles(out io.Writer, files []game.ModFile) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "FILE\tID\tNAME\tVERSION\tSIDE\tSTATUS")
	if len(files) == 0 {
		fmt.Fprintln(tw, "  (no mods installed)")
		return tw.Flush()
	}
	for _, file := range files {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			orDash(file.File), orDash(file.ID), orDash(file.Name),
			orDash(file.Version), orDash(file.Side), orDash(file.Status))
	}
	return tw.Flush()
}

// listMods reads the mod configuration of one instance.
func listMods(inst instance.Instance) (game.Mods, error) {
	store, err := modStore(inst)
	if err != nil {
		return game.Mods{}, err
	}
	return store.Mods(inst)
}

// runModsAdd adds one workshop item, one mod id or one Minecraft jar.
func runModsAdd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods add", stderr)
	workshop := fs.Bool("workshop", false, "the id is a Steam Workshop item, not a mod id")
	version := fs.String("version", "", "exact version to install (minecraft only)")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("mods add needs an instance name and an id: %w", ErrUsage)
	}

	s, inst, err := loadInstance(fs.Arg(0))
	if err != nil {
		return err
	}
	id := strings.TrimSpace(fs.Arg(1))

	manager, managerErr := modManager(inst)
	switch {
	case managerErr == nil:
		if *workshop {
			return fmt.Errorf("mods add: --workshop is not used by %s: %w", inst.Game, ErrUsage)
		}
		release, err := requireStopped(s, inst, "mods add")
		if err != nil {
			return err
		}
		defer release()

		result, err := manager.InstallMod(ctx, inst, id, *version)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "added %s -> %s\n", installLabel(result), result.File)
		if len(result.Dependencies) > 0 {
			fmt.Fprintf(stdout, "dependencies: %s\n", strings.Join(result.Dependencies, ", "))
		}
		if len(result.Replaced) > 0 {
			fmt.Fprintf(stdout, "replaced: %s\n", strings.Join(result.Replaced, ", "))
		}
		if result.Note != "" {
			fmt.Fprintf(stdout, "note: %s\n", result.Note)
		}
		return nil
	case !errors.Is(managerErr, errNoModManager):
		return managerErr
	}

	if *version != "" {
		return fmt.Errorf("mods add: --version is only used by minecraft: %w", ErrUsage)
	}
	added, err := addMod(s, inst, id, *workshop)
	if err != nil {
		return err
	}

	kind := "mod"
	if *workshop {
		kind = "workshop item"
	}
	action := "added"
	if !added {
		action = "kept"
	}
	fmt.Fprintf(stdout, "%s %s %s on %s\n", action, kind, id, inst.Name)
	return nil
}

// installLabel names one installed mod, with its version when the file has one.
func installLabel(result game.ModInstall) string {
	if result.Version == "" {
		return result.Name
	}
	return result.Name + " " + result.Version
}

// runModsOutdated compares the installed jars with the newest published build.
func runModsOutdated(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods outdated", stderr)
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("mods outdated needs exactly one instance name: %w", ErrUsage)
	}

	_, inst, err := loadInstance(fs.Arg(0))
	if err != nil {
		return err
	}
	updater, err := modUpdater(inst)
	if err != nil {
		return err
	}
	updates, err := updater.OutdatedMods(ctx, inst)
	if err != nil {
		return err
	}
	return writeModUpdates(stdout, updates)
}

// packImporter resolves the .mrpack importer of one game.
func packImporter(inst instance.Instance) (game.PackImporter, error) {
	driver, err := games.Lookup(inst.Game)
	if err != nil {
		return nil, err
	}
	importer, ok := driver.Runner.(game.PackImporter)
	if !ok {
		return nil, fmt.Errorf("%s has no pack import", driver.Label)
	}
	return importer, nil
}

// runModsImport installs the jars and overrides of one .mrpack.
func runModsImport(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods import", stderr)
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("mods import needs an instance and a pack file: %w", ErrUsage)
	}

	s, inst, err := loadInstance(fs.Arg(0))
	if err != nil {
		return err
	}
	importer, err := packImporter(inst)
	if err != nil {
		return err
	}
	release, err := requireStopped(s, inst, "mods import")
	if err != nil {
		return err
	}
	defer release()

	result, err := importer.ImportPack(ctx, inst, fs.Arg(1))
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "imported %d mods into %s\n", len(result.Installed), inst.Name)
	for _, name := range result.Installed {
		fmt.Fprintf(stdout, "  + %s\n", name)
	}
	if len(result.Skipped) > 0 {
		fmt.Fprintf(stdout, "skipped %d\n", len(result.Skipped))
		for _, name := range result.Skipped {
			fmt.Fprintf(stdout, "  = %s\n", name)
		}
	}
	if len(result.Overrides) > 0 {
		fmt.Fprintf(stdout, "overrides %d\n", len(result.Overrides))
		for _, name := range result.Overrides {
			fmt.Fprintf(stdout, "  > %s\n", name)
		}
	}
	for _, note := range result.Notes {
		fmt.Fprintf(stdout, "note    %s\n", note)
	}
	if len(result.Failed) > 0 {
		for _, failure := range result.Failed {
			fmt.Fprintf(stderr, "failed  %s\n", failure)
		}
		return fmt.Errorf("%d files could not be imported, see above", len(result.Failed))
	}
	return nil
}

// writeModUpdates prints what each jar is and what could replace it.
func writeModUpdates(out io.Writer, updates []game.ModUpdate) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "FILE\tNAME\tCURRENT\tLATEST\tCHANNEL\tSTATUS")
	if len(updates) == 0 {
		fmt.Fprintln(tw, "  (no mods installed)")
		return tw.Flush()
	}
	for _, update := range updates {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			orDash(update.File), orDash(update.Name), orDash(update.Current),
			orDash(update.Latest), orDash(update.Channel), orDash(update.Status))
	}
	return tw.Flush()
}

// addMod appends one id to the list while the server is stopped.
func addMod(s *store.Store, inst instance.Instance, id string, workshop bool) (bool, error) {
	store, err := modStore(inst)
	if err != nil {
		return false, err
	}
	release, err := requireStopped(s, inst, "mods add")
	if err != nil {
		return false, err
	}
	defer release()

	mods, err := store.Mods(inst)
	if err != nil {
		return false, err
	}
	list := &mods.Enabled
	if workshop {
		list = &mods.Workshop
	}
	for _, existing := range *list {
		if existing == id {
			return false, nil
		}
	}
	*list = append(*list, id)
	if err := store.SaveMods(inst, mods); err != nil {
		return false, err
	}
	return true, nil
}

// runModsRemove drops one workshop item, one mod id or one Minecraft jar.
func runModsRemove(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods remove", stderr)
	workshop := fs.Bool("workshop", false, "the id is a Steam Workshop item, not a mod id")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 2 {
		return fmt.Errorf("mods remove needs an instance name and an id: %w", ErrUsage)
	}

	s, inst, err := loadInstance(fs.Arg(0))
	if err != nil {
		return err
	}
	id := strings.TrimSpace(fs.Arg(1))

	manager, managerErr := modManager(inst)
	switch {
	case managerErr == nil:
		if *workshop {
			return fmt.Errorf("mods remove: --workshop is not used by %s: %w", inst.Game, ErrUsage)
		}
		release, err := requireStopped(s, inst, "mods remove")
		if err != nil {
			return err
		}
		defer release()

		removed, err := manager.RemoveMod(ctx, inst, id, false)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "removed %s from %s\n", removed, inst.Name)
		return nil
	case !errors.Is(managerErr, errNoModManager):
		return managerErr
	}

	if err := removeMod(s, inst, id, *workshop); err != nil {
		return err
	}

	kind := "mod"
	if *workshop {
		kind = "workshop item"
	}
	fmt.Fprintf(stdout, "removed %s %s from %s\n", kind, id, inst.Name)
	return nil
}

// runModsSearch asks the index for the mods this server can run.
func runModsSearch(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods search", stderr)
	limit := fs.Int("limit", 10, "results to print, at most 25")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("mods search needs an instance name and a query: %w", ErrUsage)
	}
	if *limit > 25 {
		*limit = 25
	}
	if *limit < 1 {
		*limit = 1
	}

	_, inst, err := loadInstance(fs.Arg(0))
	if err != nil {
		return err
	}
	finder, err := modFinder(inst)
	if err != nil {
		return err
	}

	query := strings.Join(fs.Args()[1:], " ")
	choices, err := finder.FindMods(ctx, inst, query, *limit)
	if err != nil {
		return err
	}

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "SLUG\tNAME\tSIDE\tDOWNLOADS")
	if len(choices) == 0 {
		fmt.Fprintln(tw, "  (no mods found)")
		return tw.Flush()
	}
	for _, choice := range choices {
		fmt.Fprintf(tw, "%s\t%s\t%s\t%d\n", choice.Slug, choice.Name, choice.Side, choice.Downloads)
	}
	return tw.Flush()
}

// removeMod drops one id from the list while the server is stopped.
func removeMod(s *store.Store, inst instance.Instance, id string, workshop bool) error {
	store, err := modStore(inst)
	if err != nil {
		return err
	}
	release, err := requireStopped(s, inst, "mods remove")
	if err != nil {
		return err
	}
	defer release()

	mods, err := store.Mods(inst)
	if err != nil {
		return err
	}
	list := &mods.Enabled
	if workshop {
		list = &mods.Workshop
	}
	kept := make([]string, 0, len(*list))
	for _, existing := range *list {
		if existing != id {
			kept = append(kept, existing)
		}
	}
	if len(kept) == len(*list) {
		return fmt.Errorf("%s is not in the list of %q", id, inst.Name)
	}
	*list = kept
	return store.SaveMods(inst, mods)
}

// needsModrinthForSides reports a jar whose manifest declares no side, so only
// Modrinth can tell whether a client or a server needs it.
func needsModrinthForSides(mods []minecraft.Mod) bool {
	for _, mod := range mods {
		if mod.Loader == minecraft.LoaderForge || mod.Loader == minecraft.LoaderNeoForge {
			return true
		}
	}
	return false
}

// loaderKind is the loader a --mc-publisher flag names; empty is allowed and
// leaves the check to the jars themselves.
func loaderKind(publisher string) (string, error) {
	switch publisher {
	case "", minecraft.LoaderFabric, minecraft.LoaderForge, minecraft.LoaderNeoForge:
		return publisher, nil
	}
	return "", fmt.Errorf("mc-publisher %q must be fabric, neoforge or forge: %w", publisher, ErrUsage)
}

// runModsScan reads a folder of jars and reports what each one needs.
func runModsScan(args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods scan", stderr)
	version := fs.String("mc-version", "", "Minecraft version to check against, such as 26.3")
	publisher := fs.String("mc-publisher", "", "loader the server runs: fabric, neoforge or forge")
	loader := fs.String("loader", "", "loader build to check against, such as 0.20.1, 66.1.9 or 26.3.0.119")
	java := fs.Int("java", 0, "Java major to check against")
	side := fs.String("side", "", "only report mods this side needs: client or server")
	offline := fs.Bool("offline", false, "skip the Modrinth lookup and trust only the jars")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("mods scan needs exactly one folder: %w", ErrUsage)
	}
	kind, err := loaderKind(*publisher)
	if err != nil {
		return err
	}

	folder := fs.Arg(0)
	mods, err := minecraft.ScanDir(folder)
	if err != nil {
		return err
	}
	if !*offline {
		matched, err := minecraft.Identify(context.Background(), mods, minecraft.NewModrinth())
		switch {
		case err != nil:
			fmt.Fprintf(stdout, "note    Modrinth could not be asked (%v); sides come from the jars\n", err)
			if needsModrinthForSides(mods) {
				fmt.Fprint(stdout, "note    Forge and NeoForge manifests declare no side, so those mods stay unknown\n")
			}
			fmt.Fprintln(stdout)
		default:
			fmt.Fprintf(stdout, "checked %d of %d jars against Modrinth\n\n", matched, len(mods))
		}
	}

	if *offline && needsModrinthForSides(mods) {
		fmt.Fprint(stdout, "note    Forge and NeoForge manifests declare no side, so without Modrinth every one stays unknown\n\n")
	}

	wanted := strings.TrimSpace(*side)
	switch wanted {
	case "", minecraft.SideClient, minecraft.SideServer:
	default:
		return fmt.Errorf("side %q must be client or server: %w", wanted, ErrUsage)
	}

	target := minecraft.Target{Game: *version, Loader: *loader, Kind: kind, Java: *java}
	missing := minecraft.Missing(mods)
	duplicates := minecraft.Duplicates(mods)

	fmt.Fprintf(stdout, "folder  %s\n", folder)
	if target.Game != "" {
		fmt.Fprintf(stdout, "target  minecraft %s", target.Game)
		if target.Loader != "" {
			fmt.Fprintf(stdout, " · loader %s", target.Loader)
		}
		if target.Java > 0 {
			fmt.Fprintf(stdout, " · java %d", target.Java)
		}
		fmt.Fprintln(stdout)
	}
	fmt.Fprintln(stdout)

	tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "MOD\tID\tVERSION\tSIDE\tFROM\tSTATUS")
	blocked := 0
	for _, mod := range mods {
		modSide, verified := mod.Sides()
		status := "ok"
		var issues []minecraft.Issue
		if target.Game != "" {
			issues = mod.Check(target)
			for _, issue := range issues {
				if issue.Fatal {
					blocked++
					status = issue.Text
					break
				}
			}
			if status == "ok" && len(issues) > 0 {
				status = issues[0].Text
			}
		}
		if !verified && status == "ok" {
			if modSide == minecraft.SideUnknown {
				status = "side unknown"
			} else {
				status = "side inferred"
			}
		}
		if skipForSide(wanted, modSide) {
			continue
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n",
			mod.Name, orDash(mod.ID), orDash(mod.Version), modSide, mod.Source(), status)
	}
	if err := tw.Flush(); err != nil {
		return err
	}

	writeMissing(stdout, missing)
	writeDuplicates(stdout, duplicates)
	if target.Game != "" {
		if blocked > 0 {
			fmt.Fprintf(stdout, "\n%d mods cannot run on this server\n", blocked)
		} else {
			fmt.Fprintln(stdout, "\nno blockers for this server")
		}
	}
	return nil
}

// unclassified counts the readable mods nobody could place on a side.
func unclassified(mods []minecraft.Mod) int {
	count := 0
	for _, mod := range mods {
		if mod.Problem != "" {
			continue
		}
		if side, _ := mod.Sides(); side == minecraft.SideUnknown {
			count++
		}
	}
	return count
}

// skipForSide reports whether a mod is irrelevant for the requested side.
func skipForSide(wanted, side string) bool {
	switch wanted {
	case minecraft.SideClient:
		return side == minecraft.SideServer
	case minecraft.SideServer:
		return side == minecraft.SideClient
	default:
		return false
	}
}

// writeMissing prints the dependencies no scanned mod provides.
func writeMissing(stdout io.Writer, missing map[string][]string) {
	if len(missing) == 0 {
		return
	}
	ids := make([]string, 0, len(missing))
	for id := range missing {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fmt.Fprintln(stdout, "\nMISSING DEPENDENCIES")
	for _, id := range ids {
		fmt.Fprintf(stdout, "  %s needs %s\n", id, strings.Join(missing[id], ", "))
	}
}

// writeDuplicates prints the mods installed more than once.
func writeDuplicates(stdout io.Writer, duplicates map[string][]string) {
	if len(duplicates) == 0 {
		return
	}
	ids := make([]string, 0, len(duplicates))
	for id := range duplicates {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	fmt.Fprintln(stdout, "\nINSTALLED TWICE")
	for _, id := range ids {
		fmt.Fprintf(stdout, "  %s: %s\n", id, strings.Join(duplicates[id], ", "))
	}
}

// orDash keeps an empty cell readable.
func orDash(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

// runModsPack writes a pack a friend can install.
func runModsPack(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) error {
	fs := newFlagSet("mods pack", stderr)
	version := fs.String("mc-version", "", "Minecraft version the pack pins")
	publisher := fs.String("mc-publisher", "", "loader the pack installs: fabric, neoforge or forge")
	loader := fs.String("loader", "", "loader build the pack pins, such as 0.20.1, 66.1.9 or 26.3.0.119")
	out := fs.String("out", ".", "folder to write the pack into")
	format := fs.String("format", minecraft.PackZip, "pack format: zip, mrpack or both")
	include := fs.String("include", "", "which mods to carry: all, server or client; asked when empty")
	name := fs.String("name", "", "pack name, empty uses the folder name")
	offline := fs.Bool("offline", false, "skip the Modrinth lookup, so every jar travels inside the pack")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("mods pack needs exactly one folder: %w", ErrUsage)
	}
	if *version == "" {
		return fmt.Errorf("mods pack needs --mc-version so the pack pins the game: %w", ErrUsage)
	}
	kind, err := loaderKind(*publisher)
	if err != nil {
		return err
	}

	folder := fs.Arg(0)
	mods, err := minecraft.ScanDir(folder)
	if err != nil {
		return err
	}
	if !*offline {
		matched, err := minecraft.Identify(ctx, mods, minecraft.NewModrinth())
		if err != nil {
			fmt.Fprintf(stdout, "note    Modrinth could not be asked (%v); every jar travels inside the pack\n", err)
		} else {
			fmt.Fprintf(stdout, "checked %d of %d jars against Modrinth\n", matched, len(mods))
		}
	}

	choice := *include
	if choice == "" {
		index, err := newWizard(stdin, stdout, nil).choose("which mods go in the pack", []string{
			"all of them",
			"only the server side",
			"only the client side",
		}, 0)
		if err != nil {
			return err
		}
		choice = []string{minecraft.IncludeAll, minecraft.IncludeServer, minecraft.IncludeClient}[index]
	}
	switch choice {
	case minecraft.IncludeAll, minecraft.IncludeServer, minecraft.IncludeClient:
	default:
		return fmt.Errorf("include %q must be all, server or client: %w", choice, ErrUsage)
	}

	packName := *name
	if packName == "" {
		packName = filepath.Base(filepath.Clean(folder))
	}

	// A mod whose side nobody could tell would be dropped from a one-sided
	// pack without asking, so ask before writing anything.
	keepUnknown := false
	if choice != minecraft.IncludeAll {
		unknown := unclassified(mods)
		if unknown > 0 {
			answer, err := newWizard(stdin, stdout, nil).confirm(
				fmt.Sprintf("%d mods have no side, add them anyway?", unknown), false)
			if err != nil {
				return err
			}
			keepUnknown = answer
		}
	}

	selected := minecraft.SelectMods(mods, choice, keepUnknown)
	result, err := minecraft.BuildPack(minecraft.PackRequest{
		Name:        packName,
		Game:        *version,
		Loader:      *loader,
		LoaderKind:  kind,
		Format:      *format,
		Include:     choice,
		KeepUnknown: keepUnknown,
		Folder:      folder,
		OutDir:      *out,
		Mods:        mods,
	})
	if err != nil {
		return err
	}

	for _, path := range result.Paths {
		fmt.Fprintf(stdout, "\npack    %s\n", path)
	}
	fmt.Fprintf(stdout, "mods    %d\n", result.Mods)
	if result.Embedded > 0 {
		fmt.Fprintf(stdout, "inside  %d without a download link\n", result.Embedded)
	}
	if skipped := len(mods) - len(selected); skipped > 0 {
		fmt.Fprintf(stdout, "left out %d mods that do not belong to this side\n", skipped)
	}
	return nil
}

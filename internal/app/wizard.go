package app

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/syberfoxx/gamehost/internal/home"
	"github.com/syberfoxx/gamehost/internal/minecraft"
)

// ErrNoInput reports an interactive question with nothing left to read.
var ErrNoInput = errors.New("no input for an interactive question")

// maxVersionChoices bounds the list a wizard prints; older ids stay reachable
// through the flag.
const maxVersionChoices = 15

// versionSource lists the builds a wizard offers, the Java one needs and the
// Fabric loader a modded server runs.
type versionSource interface {
	List(ctx context.Context, publisher string) ([]minecraft.Version, error)
	Java(ctx context.Context, version string) (int, error)
	Loader(ctx context.Context, publisher, game string) (string, error)
	// Builds lists every loader build of one game, so a pinned one is checked
	// before anything is downloaded.
	Builds(ctx context.Context, publisher, game string) ([]string, error)
}

// wizard asks the questions a creation flow needs, one at a time.
type wizard struct {
	in  *bufio.Reader
	out io.Writer
	src versionSource
}

// newWizard reads answers from stdin and writes the questions to stdout.
func newWizard(stdin io.Reader, stdout io.Writer, src versionSource) *wizard {
	return &wizard{in: bufio.NewReader(stdin), out: stdout, src: src}
}

// minecraftPlan is what the wizard decided about a Minecraft server.
type minecraftPlan struct {
	Publisher  string
	Version    string
	Java       int
	Loader     string
	EULA       bool
	OnlineMode bool
	// OnlineModeSet tells the flow that a flag already chose the answer.
	OnlineModeSet bool
}

// minecraft fills the gaps of a Minecraft plan, asking only what is missing.
// A plan that is already complete asks nothing and touches no network.
func (w *wizard) minecraft(ctx context.Context, plan minecraftPlan) (minecraftPlan, error) {
	complete := plan.Publisher != "" && plan.Version != "" && plan.EULA && plan.OnlineModeSet &&
		(!isModLoader(plan.Publisher) || plan.Loader != "")
	if complete {
		if isModLoader(plan.Publisher) {
			if err := w.keepBuild(ctx, plan); err != nil {
				return plan, err
			}
		}
		w.resolveJava(ctx, &plan)
		return plan, nil
	}

	// Mods decide the loader before the build has a name: a modded server is
	// Fabric, and asking twice would let the two answers disagree.
	if plan.Publisher == "" {
		mods, err := w.confirm("add mods?", false)
		if err != nil {
			return plan, err
		}
		if mods {
			choice, err := w.choose("mod loader", []string{
				"Fabric (the lightest)",
				"NeoForge (the modern Forge)",
				"Forge (the classic)",
			}, 0)
			if err != nil {
				return plan, err
			}
			plan.Publisher = []string{minecraft.PublisherFabric, minecraft.PublisherNeoForge, minecraft.PublisherForge}[choice]
		} else {
			choice, err := w.choose("server build", []string{"Paper (recommended)", "Vanilla"}, 0)
			if err != nil {
				return plan, err
			}
			plan.Publisher = []string{minecraft.PublisherPaper, minecraft.PublisherVanilla}[choice]
		}
	}

	if plan.Version == "" {
		version, err := w.pickVersion(ctx, plan.Publisher)
		if err != nil {
			return plan, err
		}
		plan.Version = version.ID
	}

	if isModLoader(plan.Publisher) {
		if plan.Loader != "" {
			if err := w.keepBuild(ctx, plan); err != nil {
				return plan, err
			}
		} else {
			fmt.Fprintf(w.out, "  reading the %s loader for %s\n", plan.Publisher, plan.Version)
			loader, err := w.src.Loader(ctx, plan.Publisher, plan.Version)
			if err != nil {
				return plan, fmt.Errorf("read the %s loader for %s: %w", plan.Publisher, plan.Version, err)
			}
			plan.Loader = loader
		}
	}

	w.resolveJava(ctx, &plan)

	if !plan.EULA {
		fmt.Fprint(w.out, eulaNotice)
		// The licence is always shown; the answer defaults to yes because a
		// server cannot run without it, and the player can still refuse.
		accepted, err := w.confirm("accept the Minecraft EULA", true)
		if err != nil {
			return plan, err
		}
		plan.EULA = accepted
	}

	if !plan.OnlineModeSet {
		premium, err := w.confirm("premium accounts only? (no lets cracked clients in)", true)
		if err != nil {
			return plan, err
		}
		plan.OnlineMode = premium
	}
	return plan, nil
}

// resolveJava fills the major the release needs. It only decides which runtime
// the launch picks; when the catalog cannot answer, the launch uses the java on
// PATH.
func (w *wizard) resolveJava(ctx context.Context, plan *minecraftPlan) {
	if plan.Java != 0 {
		return
	}
	java, err := w.src.Java(ctx, plan.Version)
	if err != nil {
		fmt.Fprintf(w.out, "  could not read the Java for %s: %v; the launch will use the java on PATH\n", plan.Version, err)
		return
	}
	plan.Java = java
}

// checkLoaderBuild reports a pinned loader build the publisher does not offer.
// A catalog that cannot be read is not a refusal: the caller warns and keeps
// going, because an offline machine still has to create its server; only a list
// that was read and lacks the build stops the flow (ErrUsage).
func checkLoaderBuild(ctx context.Context, src versionSource, publisher, game, build string) error {
	builds, err := src.Builds(ctx, publisher, game)
	if err != nil {
		return fmt.Errorf("read the %s builds for %s: %w", publisher, game, err)
	}
	if len(builds) == 0 {
		return fmt.Errorf("%s publishes no build for Minecraft %s: %w", publisher, game, ErrUsage)
	}
	if slices.Contains(builds, build) {
		return nil
	}
	return fmt.Errorf("%s has no build %q for Minecraft %s: %w", publisher, build, game, ErrUsage)
}

// keepBuild checks a pinned build and warns instead of failing when the catalog
// cannot be read.
func (w *wizard) keepBuild(ctx context.Context, plan minecraftPlan) error {
	err := checkLoaderBuild(ctx, w.src, plan.Publisher, plan.Version, plan.Loader)
	if err == nil || errors.Is(err, ErrUsage) {
		return err
	}
	fmt.Fprintf(w.out, "  could not check the %s builds: %v; keeping %s\n", plan.Publisher, err, plan.Loader)
	return nil
}

// isModLoader reports a publisher whose server comes from a loader installer.
func isModLoader(publisher string) bool {
	switch publisher {
	case minecraft.PublisherFabric, minecraft.PublisherNeoForge, minecraft.PublisherForge:
		return true
	}
	return false
}

// pickVersion lists the releases of one publisher and asks which one to run.
func (w *wizard) pickVersion(ctx context.Context, publisher string) (minecraft.Version, error) {
	fmt.Fprintf(w.out, "  reading %s versions\n", publisher)
	all, err := w.src.List(ctx, publisher)
	if publisher == minecraft.PublisherFabric {
		all, err = w.src.List(ctx, minecraft.PublisherVanilla)
	}
	if err != nil {
		return minecraft.Version{}, fmt.Errorf("list %s versions (pass --mc-version to skip this): %w", publisher, err)
	}

	var releases []minecraft.Version
	for _, version := range all {
		if version.Channel == minecraft.ChannelRelease {
			releases = append(releases, version)
		}
	}
	if len(releases) == 0 {
		return minecraft.Version{}, fmt.Errorf("%s publishes no release version", publisher)
	}

	shown := releases
	if len(shown) > maxVersionChoices {
		shown = shown[:maxVersionChoices]
	}
	labels := make([]string, len(shown))
	for i, version := range shown {
		labels[i] = version.ID
	}
	fmt.Fprintf(w.out, "  newest %d releases; older ones need --mc-version\n", len(shown))
	index, err := w.choose("version", labels, 0)
	if err != nil {
		return minecraft.Version{}, err
	}
	return shown[index], nil
}

// choose prints numbered options and returns the chosen index.
func (w *wizard) choose(question string, options []string, def int) (int, error) {
	for i, option := range options {
		marker := " "
		if i == def {
			marker = ">"
		}
		fmt.Fprintf(w.out, "  %s %d) %s\n", marker, i+1, option)
	}
	for {
		answer, err := w.ask(question+" (1-"+strconv.Itoa(len(options))+")", strconv.Itoa(def+1))
		if err != nil {
			return 0, err
		}
		number, convErr := strconv.Atoi(answer)
		if convErr == nil && number >= 1 && number <= len(options) {
			return number - 1, nil
		}
		fmt.Fprintf(w.out, "  %q is not one of the options\n", answer)
	}
}

// confirm asks a yes or no question and keeps asking until it gets one.
func (w *wizard) confirm(question string, def bool) (bool, error) {
	hint := "y/N"
	if def {
		hint = "Y/n"
	}
	for {
		answer, err := w.ask(question+" ["+hint+"]", "")
		if err != nil {
			return false, err
		}
		switch strings.ToLower(answer) {
		case "y", "yes", "s", "si", "sí":
			return true, nil
		case "n", "no":
			return false, nil
		case "":
			return def, nil
		}
		fmt.Fprintf(w.out, "  answer y or n\n")
	}
}

// ask prints a question and returns the trimmed answer, or the default.
func (w *wizard) ask(question, def string) (string, error) {
	fmt.Fprintf(w.out, "? %s", question)
	if def != "" {
		fmt.Fprintf(w.out, " [%s]", def)
	}
	fmt.Fprint(w.out, ": ")

	line, err := w.in.ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("%w: %s", ErrNoInput, question)
	}
	answer := strings.TrimSpace(line)
	if answer == "" {
		answer = def
	}
	return answer, nil
}

// eulaNotice is the licence summary shown before the question.
const eulaNotice = `  Mojang's EULA (https://aka.ms/MinecraftEULA) is a legal agreement between you
  and Mojang. gamehost never accepts it for you, and a server without it will not start.
`

// catalogSource reads the real catalogs through the on-disk cache.
type catalogSource struct{}

// List returns the versions one publisher offers. A Fabric server runs a
// Vanilla release, so it lists the Vanilla versions.
func (catalogSource) List(ctx context.Context, publisher string) ([]minecraft.Version, error) {
	catalog := cachedCatalog()
	if publisher == minecraft.PublisherPaper {
		return catalog.Paper(ctx)
	}
	versions, err := catalog.Vanilla(ctx)
	if err != nil {
		return nil, err
	}
	// A loader can only run the releases it publishes a build for.
	if publisher != minecraft.PublisherForge && publisher != minecraft.PublisherNeoForge {
		return versions, nil
	}
	ids := make([]string, 0, len(versions))
	for _, version := range versions {
		ids = append(ids, version.ID)
	}
	supported, err := catalog.Supported(ctx, publisher, ids)
	if err != nil {
		return nil, err
	}
	out := make([]minecraft.Version, 0, len(versions))
	for _, version := range versions {
		if supported[version.ID] {
			out = append(out, version)
		}
	}
	return out, nil
}

// Builds lists every loader build of one game version.
func (catalogSource) Builds(ctx context.Context, publisher, game string) ([]string, error) {
	catalog := cachedCatalog()
	switch publisher {
	case minecraft.PublisherNeoForge:
		return catalog.NeoForgeVersions(ctx, game)
	case minecraft.PublisherForge:
		return catalog.ForgeVersions(ctx, game)
	case minecraft.PublisherFabric:
		loaders, err := catalog.Loaders(ctx, game)
		if err != nil {
			return nil, err
		}
		out := make([]string, 0, len(loaders))
		for _, loader := range loaders {
			out = append(out, loader.Version)
		}
		return out, nil
	}
	return nil, nil
}

// Java returns the major version one release needs.
func (catalogSource) Java(ctx context.Context, version string) (int, error) {
	return cachedCatalog().Java(ctx, version)
}

// Loader returns the newest loader build of one game release.
func (catalogSource) Loader(ctx context.Context, publisher, game string) (string, error) {
	catalog := cachedCatalog()
	switch publisher {
	case minecraft.PublisherNeoForge:
		return catalog.NeoForgeLatest(ctx, game)
	case minecraft.PublisherForge:
		return catalog.ForgeLatest(ctx, game)
	default:
		return catalog.StableLoader(ctx, game)
	}
}

// cachedCatalog is the catalog a command uses: disk cache, then network.
func cachedCatalog() minecraft.Catalog {
	dir, err := home.Dir()
	if err != nil {
		return minecraft.NewCatalog(minecraft.HTTPFetcher{})
	}
	return minecraft.NewCatalog(minecraft.Cached{
		Next: minecraft.HTTPFetcher{},
		Dir:  filepath.Join(dir, "cache", "minecraft"),
		TTL:  6 * time.Hour,
	})
}

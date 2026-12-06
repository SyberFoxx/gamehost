package minecraft

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/syberfoxx/gamehost/internal/atomicfile"
	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// eulaHeader is the notice Mojang puts above the setting.
const eulaHeader = "#By changing the setting below to TRUE you are indicating your agreement to our EULA " +
	"(https://aka.ms/MinecraftEULA).\n"

// Runner is the launch, the startup files and the world reset of a Java server.
// The optional behaviours hang off it because the registry asserts them there.
type Runner struct {
	// Source is the mod index; nil uses the public Modrinth.
	Source Source
	// Open streams a pack file; nil uses HTTPS.
	Open func(ctx context.Context, url string) (io.ReadCloser, error)
}

// Launch starts the server jar with the Java the release needs.
func (Runner) Launch(inst instance.Instance) (game.Launch, error) {
	if inst.Minecraft == nil {
		return game.Launch{}, fmt.Errorf("instance %q has no minecraft build: %w", inst.Name, instance.ErrInvalid)
	}
	java, err := JVM(inst.Minecraft.Java)
	if err != nil {
		return game.Launch{}, err
	}
	heap, err := heapMB(inst.Memory)
	if err != nil {
		return game.Launch{}, err
	}
	build := *inst.Minecraft
	if build.Publisher == PublisherNeoForge || build.Publisher == PublisherForge {
		if !loaderInstalled(inst) {
			return game.Launch{}, fmt.Errorf("the %s libraries are missing, run: gamehost install %s", build.Publisher, inst.Name)
		}
		heapFlag := fmt.Sprintf("-Xmx%dM", heap)
		if build.Publisher == PublisherForge && !forgeUsesArgs(build.Version) {
			// Before 1.17 the installer wrote one jar and no argument file.
			return game.Launch{
				Path: java,
				Args: []string{heapFlag, "-jar", forgeLauncherJar(build.Version, build.LoaderVersion), "nogui"},
				Dir:  inst.DataDir,
			}, nil
		}
		return game.Launch{
			Path: java,
			Args: []string{heapFlag, "@user_jvm_args.txt", "@" + loaderArgs(build), "nogui"},
			Dir:  inst.DataDir,
		}, nil
	}

	jar := filepath.Join(inst.InstallDir, JarName)
	if _, err := os.Stat(jar); err != nil {
		return game.Launch{}, fmt.Errorf("server jar missing, run: gamehost install %s: %w", inst.Name, err)
	}
	return game.Launch{Path: java, Args: javaCommand(jar, heap), Dir: inst.DataDir}, nil
}

// SessionID returns the id the server publishes, which a Java server does not.
func (Runner) SessionID(instance.Instance) string { return "" }

// Join reports the port players connect to.
func (Runner) Join(inst instance.Instance) (string, string) {
	return "join", fmt.Sprintf("port %d TCP", inst.Network.Port)
}

// Prepare writes the licence and the settings the server reads at startup.
func (Runner) Prepare(inst instance.Instance) error {
	if inst.Minecraft == nil {
		return fmt.Errorf("instance %q has no minecraft build: %w", inst.Name, instance.ErrInvalid)
	}
	if !inst.Minecraft.EULA {
		return fmt.Errorf("start %q: %w: accept it when creating the server", inst.Name, ErrEULA)
	}
	if err := os.MkdirAll(inst.DataDir, 0o755); err != nil {
		return fmt.Errorf("create data directory: %w", err)
	}
	eula := filepath.Join(inst.DataDir, EULAName)
	if err := atomicfile.Replace(eula, []byte(eulaHeader+"eula=true\n"), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", EULAName, err)
	}
	return writeProperties(inst)
}

// ResetWorld deletes the dimension directories so the next start generates a
// new world from the seed in server.properties.
func (Runner) ResetWorld(inst instance.Instance) error {
	for _, name := range dimensionDirs(inst.World.Name) {
		if err := os.RemoveAll(filepath.Join(inst.DataDir, name)); err != nil {
			return fmt.Errorf("reset world %q: %w", name, err)
		}
	}
	return nil
}

// writeProperties updates the managed keys and leaves every other line alone.
// The player may add settings by hand; a start must not erase them.
func writeProperties(inst instance.Instance) error {
	values := map[string]string{
		"server-port": strconv.Itoa(inst.Network.Port),
		// An empty bind address listens on every interface, so the LAN and a
		// ZeroTier address both reach the same server.
		"server-ip":   "",
		"max-players": strconv.Itoa(inst.MaxPlayers),
		"level-name":  inst.World.Name,
		// Premium accounts only unless the player turned it off on purpose.
		"online-mode": strconv.FormatBool(inst.Minecraft.OnlineMode),
	}
	if inst.World.Seed != "" {
		values["level-seed"] = inst.World.Seed
	}
	// The extra keys come last, so a managed key always wins even if an old
	// instance file predates the validation.
	for key, value := range inst.Minecraft.Properties {
		if _, managed := values[key]; !managed {
			values[key] = value
		}
	}

	path := filepath.Join(inst.DataDir, PropertiesName)
	existing, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read %s: %w", PropertiesName, err)
	}
	merged := mergeProperties(string(existing), values)
	if err := atomicfile.Replace(path, []byte(merged), 0o644); err != nil {
		return fmt.Errorf("write %s: %w", PropertiesName, err)
	}
	return nil
}

// mergeProperties replaces managed keys in place and appends the missing ones,
// keeping the order and the comments of a file the player edited.
func mergeProperties(existing string, values map[string]string) string {
	pending := make(map[string]string, len(values))
	for key, value := range values {
		pending[key] = value
	}

	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(existing, "\n"), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			out = append(out, line)
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			out = append(out, line)
			continue
		}
		key = strings.TrimSpace(key)
		value, managed := pending[key]
		if !managed {
			out = append(out, line)
			continue
		}
		out = append(out, key+"="+value)
		delete(pending, key)
	}
	if existing == "" {
		out = []string{"#Minecraft server properties"}
	}

	missing := make([]string, 0, len(pending))
	for key := range pending {
		missing = append(missing, key)
	}
	sort.Strings(missing)
	for _, key := range missing {
		out = append(out, key+"="+pending[key])
	}
	return strings.Join(out, "\n") + "\n"
}

// heapMB turns the stored heap into the number the JVM flag wants.
func heapMB(memory string) (int, error) {
	_, bytes, err := instance.ParseMemory(memory)
	if err != nil {
		return 0, err
	}
	return int(bytes >> 20), nil
}

// dimensionDirs are the directories one level name owns.
func dimensionDirs(level string) []string {
	return []string{level, level + "_nether", level + "_the_end"}
}

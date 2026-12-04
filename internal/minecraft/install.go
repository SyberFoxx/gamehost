package minecraft

import (
	"context"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// Files the driver owns inside an install or data directory.
const (
	// JarName is the server jar inside the install directory.
	JarName = "server.jar"
	// PropertiesName is the settings file the server reads at startup.
	PropertiesName = "server.properties"
	// EULAName is the licence file the server demands before it boots.
	EULAName = "eula.txt"
)

// ErrEULA reports a server that cannot start until the player accepts the licence.
var ErrEULA = errors.New("the Minecraft EULA is not accepted")

// ErrHash reports a download that does not match the publisher checksum.
var ErrHash = errors.New("checksum mismatch")

// Opener starts a download. The catalog fetches small JSON; this streams the jar.
type Opener interface {
	Open(ctx context.Context, url string) (io.ReadCloser, error)
}

// Installer downloads the server jar of the chosen build.
type Installer struct {
	Catalog Catalog
	Open    Opener
	// Run executes the loader installer; nil uses java on this machine.
	Run runner
}

// ServerPath returns the entry point of one instance. A launcher-based loader
// keeps its libraries next to the world, so its entry point lives in the data
// directory; the jar builders keep it in the install directory.
func (Installer) ServerPath(inst instance.Instance) string {
	if inst.Minecraft == nil {
		return filepath.Join(inst.InstallDir, JarName)
	}
	build := *inst.Minecraft
	switch build.Publisher {
	case PublisherNeoForge:
		return filepath.Join(inst.DataDir, RunScript)
	case PublisherForge:
		if forgeUsesArgs(build.Version) {
			return filepath.Join(inst.DataDir, RunScript)
		}
		return filepath.Join(inst.DataDir, forgeLauncherJar(build.Version, build.LoaderVersion))
	}
	return filepath.Join(inst.InstallDir, JarName)
}

// Install downloads and verifies the jar of the instance build.
func (i Installer) Install(ctx context.Context, inst instance.Instance, out io.Writer) error {
	if inst.Minecraft == nil {
		return fmt.Errorf("instance %q has no minecraft build: %w", inst.Name, instance.ErrInvalid)
	}
	build := *inst.Minecraft

	if build.Publisher == PublisherNeoForge || build.Publisher == PublisherForge {
		return i.installLoader(ctx, inst, build, out)
	}

	artifact, err := i.artifact(ctx, build)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(inst.InstallDir, 0o755); err != nil {
		return fmt.Errorf("create install directory: %w", err)
	}

	size := "size unknown"
	if artifact.Size > 0 {
		size = humanBytes(artifact.Size)
	}
	label := build.Publisher
	if build.LoaderVersion != "" {
		label += " " + build.LoaderVersion
	}
	fmt.Fprintf(out, "minecraft: downloading %s %s (%s)\n", label, build.Version, size)
	if err := i.download(ctx, artifact, filepath.Join(inst.InstallDir, JarName)); err != nil {
		return err
	}
	fmt.Fprintf(out, "minecraft: %s is ready\n", i.ServerPath(inst))
	return nil
}

// installLoader downloads a loader installer and runs it in the data directory,
// because the libraries, the argument file and the world have to share one.
func (i Installer) installLoader(ctx context.Context, inst instance.Instance, build instance.MinecraftSettings, out io.Writer) error {
	java, err := JVM(build.Java)
	if err != nil {
		return err
	}
	artifact, err := i.loaderInstaller(ctx, build)
	if err != nil {
		return err
	}

	fmt.Fprintf(out, "minecraft: downloading the %s %s installer\n", build.Publisher, build.LoaderVersion)
	run := i.Run
	if run == nil {
		run = runJava
	}
	want := RunScript
	if build.Publisher == PublisherForge && !forgeUsesArgs(build.Version) {
		want = forgeLauncherJar(build.Version, build.LoaderVersion)
	}
	if err := installWithInstaller(ctx, i.Catalog, i.Open, artifact, inst.DataDir, java, run, want, out); err != nil {
		return err
	}
	fmt.Fprintf(out, "minecraft: %s is ready\n", i.ServerPath(inst))
	return nil
}

// loaderInstaller returns the installer of a launcher-based build.
func (i Installer) loaderInstaller(ctx context.Context, build instance.MinecraftSettings) (Artifact, error) {
	switch build.Publisher {
	case PublisherNeoForge:
		return i.Catalog.NeoForgeInstaller(ctx, build.LoaderVersion)
	case PublisherForge:
		return i.Catalog.ForgeInstaller(ctx, build.Version, build.LoaderVersion)
	default:
		return Artifact{}, fmt.Errorf("publisher %q has no installer: %w", build.Publisher, instance.ErrInvalid)
	}
}

// artifact asks the catalog for the jar of one build.
func (i Installer) artifact(ctx context.Context, build instance.MinecraftSettings) (Artifact, error) {
	switch build.Publisher {
	case PublisherVanilla:
		return i.Catalog.VanillaServer(ctx, build.Version)
	case PublisherPaper:
		return i.Catalog.PaperServer(ctx, build.Version)
	case PublisherFabric:
		installer, err := i.Catalog.Installer(ctx)
		if err != nil {
			return Artifact{}, err
		}
		return i.Catalog.FabricServer(ctx, build.Version, build.LoaderVersion, installer)
	default:
		return Artifact{}, fmt.Errorf("publisher %q: %w", build.Publisher, instance.ErrInvalid)
	}
}

// download streams the jar to a temporary file, verifies its hash and only then
// renames it over the target, so a broken download never looks installed.
func (i Installer) download(ctx context.Context, artifact Artifact, target string) error {
	if i.Open == nil {
		return fmt.Errorf("minecraft: no downloader configured")
	}
	body, err := i.Open.Open(ctx, artifact.URL)
	if err != nil {
		return fmt.Errorf("download %s: %w", artifact.URL, err)
	}
	defer func() { _ = body.Close() }()

	tmp, err := os.CreateTemp(filepath.Dir(target), ".download-*")
	if err != nil {
		return fmt.Errorf("create temporary jar: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }() // no-op after a successful rename

	sha1Hash := sha1.New()
	sha256Hash := sha256.New()
	if _, err := io.Copy(io.MultiWriter(tmp, sha1Hash, sha256Hash), body); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("download %s: %w", artifact.URL, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary jar: %w", err)
	}

	if err := verify(artifact, sha1Hash.Sum(nil), sha256Hash.Sum(nil)); err != nil {
		return err
	}
	// CreateTemp starts at 0600; a server jar is an ordinary file.
	if err := os.Chmod(name, 0o644); err != nil {
		return fmt.Errorf("chmod temporary jar: %w", err)
	}
	if err := os.Rename(name, target); err != nil {
		return fmt.Errorf("install %s: %w", target, err)
	}
	return nil
}

// verify compares the hash the publisher signed with the one that arrived. A
// publisher that signs nothing is trusted through TLS only, and the install
// says so; every other download must match.
func verify(artifact Artifact, sha1Sum, sha256Sum []byte) error {
	switch {
	case artifact.SHA1 == "" && artifact.SHA256 == "":
		return nil
	case artifact.SHA256 != "":
		if got := hex.EncodeToString(sha256Sum); got != artifact.SHA256 {
			return fmt.Errorf("%w: sha256 %s, want %s", ErrHash, got, artifact.SHA256)
		}
	case artifact.SHA1 != "":
		if got := hex.EncodeToString(sha1Sum); got != artifact.SHA1 {
			return fmt.Errorf("%w: sha1 %s, want %s", ErrHash, got, artifact.SHA1)
		}
	default:
		return fmt.Errorf("%w: the publisher signed no checksum", ErrHash)
	}
	return nil
}

// humanBytes formats a size the way a person reads it.
func humanBytes(size int64) string {
	const unit = 1024
	if size < unit {
		return fmt.Sprintf("%d B", size)
	}
	div, exp := int64(unit), 0
	for n := size / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(size)/float64(div), "KMGTPE"[exp])
}

// Registration is the Minecraft driver as the registry expects it.
func Registration() game.Registration {
	open := HTTPOpener{}
	catalog := NewCatalog(HTTPFetcher{})
	return game.Registration{
		Game:      instance.GameMinecraft,
		Label:     "Minecraft",
		Installer: Installer{Catalog: catalog, Open: open},
		Runner:    Runner{},
	}
}

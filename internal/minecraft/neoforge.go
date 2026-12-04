package minecraft

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// A loader built with an installer is launched through the script it writes.
const (
	// RunScript is the launcher NeoForge and Forge write on install.
	RunScript = "run.sh"
	// runBat is the same launcher for Windows, kept for the error message.
	runBat = "run.bat"
)

// neoForgeMaven is where NeoForge publishes installers.
const neoForgeMaven = "https://maven.neoforged.net/releases/net/neoforged/neoforge"

// NeoForgeVersions lists the NeoForge builds of one game version, newest last.
// The ids encode the game: 26.3.0.119 is Minecraft 26.3, 21.1.268 is 1.21.1.
func (c Catalog) NeoForgeVersions(ctx context.Context, game string) ([]string, error) {
	body, err := c.fetch.Get(ctx, neoForgeMaven+"/maven-metadata.xml")
	if err != nil {
		return nil, fmt.Errorf("read the NeoForge versions: %w", err)
	}

	var doc struct {
		Versioning struct {
			Versions []string `xml:"versions>version"`
		} `xml:"versioning"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode the NeoForge versions: %w", err)
	}

	prefix := NeoForgePrefix(game) + "."
	out := make([]string, 0, len(doc.Versioning.Versions))
	for _, version := range doc.Versioning.Versions {
		if strings.HasPrefix(version, prefix) {
			out = append(out, version)
		}
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("NeoForge publishes no build for Minecraft %s: %w", game, ErrVersionNotFound)
	}
	return out, nil
}

// NeoForgePrefix turns a game version into the prefix NeoForge uses, dropping
// the leading 1. of the old scheme: 1.21.1 becomes 21.1, 26.3 stays 26.3.
func NeoForgePrefix(game string) string {
	return strings.TrimPrefix(game, "1.")
}

// NeoForgeLatest returns the newest NeoForge build of one game version.
func (c Catalog) NeoForgeLatest(ctx context.Context, game string) (string, error) {
	versions, err := c.NeoForgeVersions(ctx, game)
	if err != nil {
		return "", err
	}
	// The metadata lists builds in release order, so the last match wins.
	return versions[len(versions)-1], nil
}

// NeoForgeInstaller returns the installer of one NeoForge build. Maven
// publishes a sha1 next to it, which the install verifies.
func (c Catalog) NeoForgeInstaller(ctx context.Context, version string) (Artifact, error) {
	base := fmt.Sprintf("%s/%s/neoforge-%s-installer.jar", neoForgeMaven, version, version)
	artifact := Artifact{URL: base}
	if body, err := c.fetch.Get(ctx, base+".sha1"); err == nil {
		artifact.SHA1 = strings.ToLower(strings.TrimSpace(string(body)))
	}
	return artifact, nil
}

// runner runs one command with a working directory, so a test can watch it.
type runner func(ctx context.Context, dir, bin string, out io.Writer, args ...string) error

// runJava is the real runner: it starts java and streams its output.
func runJava(ctx context.Context, dir, bin string, out io.Writer, args ...string) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Stdout = out
	cmd.Stderr = out
	if err := cmd.Run(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			return fmt.Errorf("%s exited with code %d: %w", filepath.Base(bin), exit.ExitCode(), err)
		}
		return fmt.Errorf("run %s: %w", filepath.Base(bin), err)
	}
	return nil
}

// installWithInstaller downloads a loader installer into dir and runs it there.
// The installer writes the libraries, the run scripts and the argument file the
// launch reads, so dir has to be the directory the server later runs in.
func installWithInstaller(ctx context.Context, catalog Catalog, open Opener, artifact Artifact, dir, java string, run runner, out io.Writer) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create install directory: %w", err)
	}
	installer := filepath.Join(dir, ".loader-installer.jar")
	defer func() { _ = os.Remove(installer) }()

	if err := (Installer{Catalog: catalog, Open: open}).download(ctx, artifact, installer); err != nil {
		return err
	}

	fmt.Fprintf(out, "minecraft: running the installer\n")
	if err := run(ctx, dir, java, out, "-jar", filepath.Base(installer), "--installServer", "."); err != nil {
		return fmt.Errorf("install the loader: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dir, RunScript)); err != nil {
		if _, batErr := os.Stat(filepath.Join(dir, runBat)); batErr == nil {
			return fmt.Errorf("the installer wrote %s instead of %s", runBat, RunScript)
		}
		return fmt.Errorf("the installer did not write %s: %w", RunScript, err)
	}
	return nil
}

// neoForgeArgs returns the relative argument file the launch reads.
func neoForgeArgs(version string) string {
	return filepath.Join("libraries", "net", "neoforged", "neoforge", version, "unix_args.txt")
}

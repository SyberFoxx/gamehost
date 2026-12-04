package minecraft

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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

// neoForgeLegacyMaven is the Forge artifact NeoForge used for the 1.20.1 line,
// the only release it published before taking its own artifact name.
const neoForgeLegacyMaven = "https://maven.neoforged.net/releases/net/neoforged/forge"

// legacyNeoForgeID matches the ids of that line, which keep the whole game
// version: 1.20.1-47.1.106. A modern id starts with the game without the
// leading 1 (26.3.0.119) and may end in -beta, so the leading 1 is what tells
// the two apart.
var legacyNeoForgeID = regexp.MustCompile(`^1\.\d+\.\d+-`)

// neoForgeLine is one maven coordinate NeoForge builds are published under.
type neoForgeLine struct {
	maven  string
	prefix string
}

// neoForgeLines are the coordinates a game may be published under, in the
// order they are tried. A modern game lives under the neoforge artifact with
// the leading 1 of the game dropped; 1.20.1 lives under the Forge artifact it
// inherited, with the whole game version in the id.
func neoForgeLines(game string) []neoForgeLine {
	return []neoForgeLine{
		{neoForgeMaven, NeoForgePrefix(game) + "."},
		{neoForgeLegacyMaven, game + "-"},
	}
}

// NeoForgeVersions lists the NeoForge builds of one game version, newest last.
// The ids encode the game: 26.3.0.119 is Minecraft 26.3, 21.1.268 is 1.21.1,
// and 1.20.1-47.1.106 is the line still published as Forge.
func (c Catalog) NeoForgeVersions(ctx context.Context, game string) ([]string, error) {
	for _, line := range neoForgeLines(game) {
		all, err := c.mavenVersions(ctx, line.maven)
		if err != nil {
			return nil, fmt.Errorf("read the NeoForge versions: %w", err)
		}
		out := make([]string, 0, len(all))
		for _, version := range all {
			if strings.HasPrefix(version, line.prefix) {
				out = append(out, version)
			}
		}
		if len(out) > 0 {
			return out, nil
		}
	}
	return nil, fmt.Errorf("NeoForge publishes no build for Minecraft %s: %w", game, ErrVersionNotFound)
}

// mavenVersions reads the version list of one maven artifact.
func (c Catalog) mavenVersions(ctx context.Context, artifact string) ([]string, error) {
	body, err := c.fetch.Get(ctx, artifact+"/maven-metadata.xml")
	if err != nil {
		return nil, err
	}
	var doc struct {
		Versioning struct {
			Versions []string `xml:"versions>version"`
		} `xml:"versioning"`
	}
	if err := xml.Unmarshal(body, &doc); err != nil {
		return nil, fmt.Errorf("decode %s: %w", artifact, err)
	}
	return doc.Versioning.Versions, nil
}

// NeoForgePrefix turns a game version into the prefix NeoForge uses, dropping
// the leading 1. of the old scheme: 1.21.1 becomes 21.1, 26.3 stays 26.3.
func NeoForgePrefix(game string) string {
	return strings.TrimPrefix(game, "1.")
}

// NeoForgeLatest returns the newest stable NeoForge build of one game version.
// The metadata lists builds in release order, so the last match wins; the betas
// it also publishes are skipped unless a game has nothing else.
func (c Catalog) NeoForgeLatest(ctx context.Context, game string) (string, error) {
	versions, err := c.NeoForgeVersions(ctx, game)
	if err != nil {
		return "", err
	}
	for i := len(versions) - 1; i >= 0; i-- {
		if !strings.HasSuffix(versions[i], "-beta") {
			return versions[i], nil
		}
	}
	return versions[len(versions)-1], nil
}

// NeoForgeInstaller returns the installer of one NeoForge build. Maven
// publishes a sha1 next to it, which the install verifies.
func (c Catalog) NeoForgeInstaller(ctx context.Context, version string) (Artifact, error) {
	group := neoForgeGroup(version)
	base := fmt.Sprintf("%s/%s/%s-%s-installer.jar", neoForgeMavenFor(group), version, group, version)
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
// The installer writes the libraries and either the run script of a modern
// loader or the jar of an older one, so dir has to be the directory the server
// later runs in; want is the file the install has to leave behind.
func installWithInstaller(ctx context.Context, catalog Catalog, open Opener, artifact Artifact, dir, java string, run runner, want string, out io.Writer) error {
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
	if _, err := os.Stat(filepath.Join(dir, want)); err != nil {
		// The Windows script is the mistake worth naming: it means the loader
		// ran but wrote the wrong launcher.
		if want == RunScript {
			if _, batErr := os.Stat(filepath.Join(dir, runBat)); batErr == nil {
				return fmt.Errorf("the installer wrote %s instead of %s", runBat, want)
			}
		}
		return fmt.Errorf("the installer did not write %s: %w", want, err)
	}
	return nil
}

// neoForgeGroup is the artifact a build is published under.
func neoForgeGroup(version string) string {
	if legacyNeoForgeID.MatchString(version) {
		return "forge"
	}
	return "neoforge"
}

// neoForgeMavenFor is where one NeoForge artifact lives.
func neoForgeMavenFor(group string) string {
	if group == "forge" {
		return neoForgeLegacyMaven
	}
	return neoForgeMaven
}

// neoForgeArgs returns the relative argument file the launch reads.
func neoForgeArgs(version string) string {
	return filepath.Join("libraries", "net", "neoforged", neoForgeGroup(version), version, "unix_args.txt")
}

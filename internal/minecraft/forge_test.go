package minecraft

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// covers the launch style each Forge version uses
func TestForgeUsesArgs(t *testing.T) {
	t.Parallel()

	cases := map[string]bool{
		"1.12.2": false,
		"1.16.5": false,
		"1.17":   true,
		"1.20.1": true,
		"26.3":   true,
	}
	for game, want := range cases {
		if got := forgeUsesArgs(game); got != want {
			t.Errorf("forgeUsesArgs(%q) = %v, want %v", game, got, want)
		}
	}
}

// forgeInstance builds an instance of one Forge build.
func forgeInstance(t *testing.T, game, build string, java int) instance.Instance {
	t.Helper()
	root := t.TempDir()
	inst, err := instance.New("forge", instance.Options{
		Game:                instance.GameMinecraft,
		MaxPlayers:          10,
		MinecraftPublisher:  PublisherForge,
		MinecraftVersion:    game,
		MinecraftLoader:     build,
		MinecraftJava:       java,
		MinecraftOnlineMode: true,
		EULA:                true,
		InstallDir:          filepath.Join(root, "files"),
		DataDir:             filepath.Join(root, "data"),
	})
	if err != nil {
		t.Fatalf("instance.New() error = %v", err)
	}
	return inst
}

// sha1Of is the checksum the forge metadata publishes next to an installer.
func sha1Of(body string) string {
	sum := sha1.Sum([]byte(body))
	return hex.EncodeToString(sum[:]) + "\n"
}

// emitter writes one file and records the installer command.
type emitter struct {
	dir  string
	file string
	args []string
}

func (e *emitter) run(_ context.Context, dir, _ string, _ io.Writer, args ...string) error {
	e.dir = dir
	e.args = args
	target := filepath.Join(dir, e.file)
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return err
	}
	return os.WriteFile(target, []byte("#!/bin/sh\n"), 0o755)
}

// covers a Forge older than 1.17 installing its jar and launching with -jar
func TestForgeLegacyInstallAndLaunch(t *testing.T) {
	t.Parallel()

	body := "installer"
	catalog := NewCatalog(loaderFetcher{bodies: map[string]string{
		forgeMaven + "/1.16.5-36.2.34/forge-1.16.5-36.2.34-installer.jar":      body,
		forgeMaven + "/1.16.5-36.2.34/forge-1.16.5-36.2.34-installer.jar.sha1": sha1Of(body),
	}})
	inst := forgeInstance(t, "1.16.5", "36.2.34", 8)
	run := &emitter{file: forgeLauncherJar("1.16.5", "36.2.34")}

	var out bytes.Buffer
	if err := (Installer{Catalog: catalog, Open: fakeOpener{body: body}, Run: run.run}).
		Install(context.Background(), inst, &out); err != nil {
		t.Fatalf("Install() error = %v\n%s", err, out.String())
	}
	if run.dir != inst.DataDir {
		t.Errorf("runner dir = %q, want the data directory", run.dir)
	}
	if got := strings.Join(run.args, " "); got != "-jar .loader-installer.jar --installServer ." {
		t.Errorf("args = %q", got)
	}
	if got := (Installer{}).ServerPath(inst); got != filepath.Join(inst.DataDir, "forge-1.16.5-36.2.34.jar") {
		t.Errorf("server path = %q", got)
	}

	launch, err := (Runner{}).Launch(inst)
	if err != nil {
		t.Fatalf("Launch() error = %v", err)
	}
	joined := strings.Join(launch.Args, " ")
	for _, want := range []string{"-jar", "forge-1.16.5-36.2.34.jar", "nogui"} {
		if !strings.Contains(joined, want) {
			t.Errorf("args = %q, missing %q", joined, want)
		}
	}
	if strings.Contains(joined, "unix_args.txt") {
		t.Errorf("args = %q, want no argument file before 1.17", joined)
	}
	if launch.Dir != inst.DataDir {
		t.Errorf("dir = %q", launch.Dir)
	}
}

// covers an old Forge installer that writes no launcher jar
func TestForgeLegacyWithoutJar(t *testing.T) {
	t.Parallel()

	body := "installer"
	catalog := NewCatalog(loaderFetcher{bodies: map[string]string{
		forgeMaven + "/1.12.2-14.23.5.2859/forge-1.12.2-14.23.5.2859-installer.jar":      body,
		forgeMaven + "/1.12.2-14.23.5.2859/forge-1.12.2-14.23.5.2859-installer.jar.sha1": sha1Of(body),
	}})
	inst := forgeInstance(t, "1.12.2", "14.23.5.2859", 8)
	run := &emitter{file: "unrelated.txt"}

	err := (Installer{Catalog: catalog, Open: fakeOpener{body: body}, Run: run.run}).
		Install(context.Background(), inst, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "forge-1.12.2-14.23.5.2859.jar") {
		t.Fatalf("error = %v, want it to name the missing jar", err)
	}
}

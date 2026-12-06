package app

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/minecraft"
	"github.com/syberfoxx/gamehost/internal/store"
)

// fakeSource serves a fixed catalog so a wizard test never opens a socket.
type fakeSource struct {
	publishers  []string
	java        int
	loader      string
	builds      []string
	loaderCalls int
	err         error
}

func (f *fakeSource) List(_ context.Context, publisher string) ([]minecraft.Version, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.publishers = append(f.publishers, publisher)
	return []minecraft.Version{
		{ID: "26.4-rc-1", Publisher: publisher, Channel: minecraft.ChannelSnapshot},
		{ID: "26.3", Publisher: publisher, Channel: minecraft.ChannelRelease},
		{ID: "26.2", Publisher: publisher, Channel: minecraft.ChannelRelease},
	}, nil
}

func (f *fakeSource) Java(context.Context, string) (int, error) {
	return f.java, f.err
}

func (f *fakeSource) Builds(context.Context, string, string) ([]string, error) {
	return f.builds, f.err
}

func (f *fakeSource) Loader(context.Context, string, string) (string, error) {
	f.loaderCalls++
	if f.loader == "" {
		return "0.20.1", f.err
	}
	return f.loader, f.err
}

// runWizard drives one flow with scripted answers.
func runWizard(t *testing.T, src versionSource, plan minecraftPlan, answers string) (minecraftPlan, string) {
	t.Helper()

	var out bytes.Buffer
	got, err := newWizard(strings.NewReader(answers), &out, src).minecraft(context.Background(), plan)
	if err != nil {
		t.Fatalf("minecraft() error = %v\n%s", err, out.String())
	}
	return got, out.String()
}

// covers every question in order and the loader that comes with each answer
func TestWizardFullFlow(t *testing.T) {
	t.Parallel()

	src := &fakeSource{java: 25}
	// mods no, build Paper, version 1 (26.3), EULA yes, premium no
	plan, out := runWizard(t, src, minecraftPlan{OnlineMode: true}, "n\n1\n1\ny\nn\n")

	if plan.Publisher != minecraft.PublisherPaper {
		t.Errorf("publisher = %q, want paper", plan.Publisher)
	}
	if plan.Version != "26.3" {
		t.Errorf("version = %q, want 26.3 (the snapshot must not be offered)", plan.Version)
	}
	if plan.Java != 25 {
		t.Errorf("java = %d, want 25", plan.Java)
	}
	if !plan.EULA {
		t.Error("EULA = false, want true")
	}
	if plan.OnlineMode {
		t.Error("OnlineMode = true, want the cracked answer")
	}
	if !strings.Contains(out, "MinecraftEULA") {
		t.Errorf("output never shows the licence:\n%s", out)
	}
}

// covers the default answers: Paper, newest release, no mods, EULA yes, premium
func TestWizardDefaults(t *testing.T) {
	t.Parallel()

	plan, _ := runWizard(t, &fakeSource{java: 25}, minecraftPlan{OnlineMode: true}, "\n\n\n\n\n")

	if plan.Publisher != minecraft.PublisherPaper {
		t.Errorf("publisher = %q, want the Paper default", plan.Publisher)
	}
	if plan.Version != "26.3" {
		t.Errorf("version = %q, want the newest release", plan.Version)
	}
	if !plan.EULA {
		t.Error("the licence default is not yes, but the server cannot run without it")
	}
}

// covers the licence still being refused when the player says no
func TestWizardEULAStillAskable(t *testing.T) {
	t.Parallel()

	plan, out := runWizard(t, &fakeSource{java: 25}, minecraftPlan{OnlineMode: true}, "n\n1\n1\nn\nn\n")
	if plan.EULA {
		t.Error("a no answer accepted the licence")
	}
	if !strings.Contains(out, "MinecraftEULA") {
		t.Errorf("the licence text was not shown:\n%s", out)
	}
}

// covers mods choosing Fabric with a loader, and skipping the build question
func TestWizardModsChooseFabric(t *testing.T) {
	t.Parallel()

	// mods yes, loader 1 (Fabric), version 1, EULA yes, premium yes
	plan, _ := runWizard(t, &fakeSource{java: 21, loader: "0.20.1"}, minecraftPlan{}, "y\n1\n1\ny\ny\n")
	if plan.Publisher != minecraft.PublisherFabric {
		t.Fatalf("publisher = %q, want fabric", plan.Publisher)
	}
	if plan.Loader != "0.20.1" {
		t.Fatalf("loader = %q, want the stable loader", plan.Loader)
	}
	if plan.Version != "26.3" {
		t.Fatalf("version = %q, want a vanilla release Fabric can load", plan.Version)
	}
}

// covers a complete plan asking nothing at all
func TestWizardSkipsCompletePlan(t *testing.T) {
	t.Parallel()

	src := &fakeSource{err: errors.New("the test must not read the catalog")}
	plan := minecraftPlan{
		Publisher:     minecraft.PublisherPaper,
		Version:       "26.3",
		EULA:          true,
		OnlineMode:    false,
		OnlineModeSet: true,
	}
	got, err := newWizard(strings.NewReader(""), &bytes.Buffer{}, src).minecraft(context.Background(), plan)
	if err != nil {
		t.Fatalf("minecraft() error = %v", err)
	}
	if got != plan {
		t.Errorf("plan changed: %+v", got)
	}
}

// covers an offline catalog reported with the flag that skips it
func TestWizardCatalogFailure(t *testing.T) {
	t.Parallel()

	var out bytes.Buffer
	// mods no, build paper, then the catalog fails
	_, err := newWizard(strings.NewReader("n\n1\n"), &out, &fakeSource{err: errors.New("offline")}).
		minecraft(context.Background(), minecraftPlan{})
	if err == nil {
		t.Fatal("minecraft() error = nil, want a catalog error")
	}
	if !strings.Contains(err.Error(), "--mc-version") {
		t.Errorf("error = %v, want it to name the flag", err)
	}
}

// covers empty stdin on a question that needs an answer
func TestWizardNoInput(t *testing.T) {
	t.Parallel()

	_, err := newWizard(strings.NewReader(""), &bytes.Buffer{}, &fakeSource{}).
		minecraft(context.Background(), minecraftPlan{})
	if !errors.Is(err, ErrNoInput) {
		t.Fatalf("error = %v, want %v", err, ErrNoInput)
	}
}

// covers a create that skips every question because the flags say it all
func TestCreateMinecraftWithoutQuestions(t *testing.T) {
	// t.Setenv forbids t.Parallel.
	t.Setenv("GAMEHOST_HOME", t.TempDir())

	out, err := runArgsIn(t, "",
		"create", "java", "--game", "minecraft",
		"--mc-version", "26.3", "--mc-publisher", "paper",
		"--eula", "--online-mode=false", "--max-players", "12",
	)
	if err != nil {
		t.Fatalf("create error = %v\n%s", err, out)
	}

	s := store.New(os.Getenv("GAMEHOST_HOME"))
	inst, err := s.Load("java")
	if err != nil {
		t.Fatal(err)
	}
	if inst.Minecraft == nil {
		t.Fatal("the instance has no minecraft settings")
	}
	if inst.Minecraft.Version != "26.3" || inst.Minecraft.Publisher != "paper" {
		t.Errorf("build = %+v", inst.Minecraft)
	}
	if !inst.Minecraft.EULA {
		t.Error("EULA = false after --eula")
	}
	if inst.Minecraft.OnlineMode {
		t.Error("OnlineMode = true after --online-mode=false")
	}
	if inst.MaxPlayers != 12 {
		t.Errorf("MaxPlayers = %d, want 12", inst.MaxPlayers)
	}
	if inst.Network.Port != instance.MinecraftPort {
		t.Errorf("port = %d, want the minecraft default", inst.Network.Port)
	}
}

// covers a loader build the player pinned from the command line
func TestWizardKeepsChosenLoader(t *testing.T) {
	t.Parallel()

	src := &fakeSource{java: 25, builds: []string{"47.2.0", "47.3.0"}}
	plan, out := runWizard(t, src, minecraftPlan{
		Publisher: minecraft.PublisherForge, Version: "1.20.1", Loader: "47.2.0",
		EULA: true, OnlineMode: true, OnlineModeSet: true,
	}, "")

	if plan.Loader != "47.2.0" {
		t.Errorf("loader = %q, want the chosen build", plan.Loader)
	}
	if src.loaderCalls != 0 {
		t.Errorf("loader resolved %d times, want the chosen build kept", src.loaderCalls)
	}
	if strings.Contains(out, "reading the forge loader") {
		t.Errorf("the wizard resolved a loader it already had:\n%s", out)
	}
}

// covers a pinned loader build the publisher does not have
func TestWizardRejectsUnknownLoader(t *testing.T) {
	t.Parallel()

	src := &fakeSource{java: 25, builds: []string{"47.2.0"}}
	var out bytes.Buffer
	_, err := newWizard(strings.NewReader(""), &out, src).minecraft(context.Background(), minecraftPlan{
		Publisher: minecraft.PublisherForge, Version: "1.20.1", Loader: "9.9.9",
		EULA: true, OnlineMode: true, OnlineModeSet: true,
	})
	if err == nil || !strings.Contains(err.Error(), "9.9.9") {
		t.Fatalf("error = %v, want it to name the build", err)
	}
}

// covers a fully specified create still learning which Java it needs
func TestWizardCompletePlanReadsJava(t *testing.T) {
	t.Parallel()

	src := &fakeSource{java: 8, builds: []string{"36.2.34"}}
	plan, _ := runWizard(t, src, minecraftPlan{
		Publisher: minecraft.PublisherForge, Version: "1.16.5", Loader: "36.2.34",
		EULA: true, OnlineMode: true, OnlineModeSet: true,
	}, "")
	if plan.Java != 8 {
		t.Errorf("java = %d, want the release major", plan.Java)
	}
}

// covers a pinned build kept when the catalog cannot be read offline
func TestWizardKeepsBuildWhenCatalogFails(t *testing.T) {
	t.Parallel()

	src := &fakeSource{java: 17, builds: nil, err: errors.New("offline")}
	plan, out := runWizard(t, src, minecraftPlan{
		Publisher: minecraft.PublisherForge, Version: "1.20.1", Loader: "47.2.0",
		EULA: true, OnlineMode: true, OnlineModeSet: true,
	}, "")
	if plan.Loader != "47.2.0" {
		t.Errorf("loader = %q, want it kept", plan.Loader)
	}
	if !strings.Contains(out, "could not check") {
		t.Errorf("the wizard did not warn:\n%s", out)
	}
}

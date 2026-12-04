package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// minecraftFake is a backend whose game list ends with Minecraft.
func minecraftFake() *fake {
	return &fake{
		games: []GameChoice{
			{Name: gameCoreKeeper, Label: "Core Keeper"},
			{Name: gameMinecraft, Label: "Minecraft"},
		},
		versions: []string{"26.3", "26.2", "26.1.2"},
	}
}

// pickMinecraft moves the game choice to Minecraft and returns the reload.
func pickMinecraft(t *testing.T, form *form) tea.Cmd {
	t.Helper()
	game := indexOf(t, form.fields, "game")
	form.fields[game].current = 1
	return form.loadVersions()
}

// loadVersions runs a load command and feeds its message back into the form.
func loadVersions(t *testing.T, form *form, cmd tea.Cmd) {
	t.Helper()
	msgs := drain(t, cmd)
	msg := find[versionsMsg](t, msgs)
	if _, next := form.Update(msg); next != nil {
		t.Fatalf("versionsMsg left a command behind")
	}
}

// covers the version row filling from the catalog of the chosen build
func TestCreateFormLoadsVersions(t *testing.T) {
	t.Parallel()

	f := minecraftFake()
	form := newCreateForm(context.Background(), f.backend()).(*form)
	loadVersions(t, form, pickMinecraft(t, form))

	if f.versionsAt != "paper" {
		t.Fatalf("asked for %q versions, want paper", f.versionsAt)
	}
	version := form.fields[indexOf(t, form.fields, "mc-version")]
	if len(version.choices) != 3 {
		t.Fatalf("version choices = %d, want 3", len(version.choices))
	}
	if got := version.value(); got != "26.3" {
		t.Fatalf("version = %q, want the newest release", got)
	}
	if !strings.Contains(form.View(100, 40), "26.3") {
		t.Fatalf("the version row is not drawn:\n%s", form.View(100, 40))
	}
}

// covers the spinner while the catalog is still being read
func TestCreateFormVersionSpinner(t *testing.T) {
	t.Parallel()

	form := newCreateForm(context.Background(), minecraftFake().backend()).(*form)
	cmd := pickMinecraft(t, form)
	if cmd == nil {
		t.Fatal("changing the game did not start a catalog read")
	}

	before := form.View(100, 40)
	if !strings.Contains(before, "reading versions") {
		t.Fatalf("no loading line:\n%s", before)
	}
	first := versionSpinner[form.versions.frame%len(versionSpinner)]

	// One tick advances the animation and asks for the next one.
	_, next := form.Update(tickMsg{})
	if next == nil {
		t.Fatal("the spinner stopped ticking while loading")
	}
	after := form.View(100, 40)
	second := versionSpinner[form.versions.frame%len(versionSpinner)]
	if first == second {
		t.Fatalf("the spinner frame did not move: %q", first)
	}
	if !strings.Contains(after, second) {
		t.Fatalf("the new frame is not drawn:\n%s", after)
	}
}

// covers a catalog failure shown instead of an empty list
func TestCreateFormVersionError(t *testing.T) {
	t.Parallel()

	f := minecraftFake()
	f.versionsErr = errors.New("offline")
	form := newCreateForm(context.Background(), f.backend()).(*form)
	loadVersions(t, form, pickMinecraft(t, form))

	view := form.View(100, 40)
	if !strings.Contains(view, "offline") {
		t.Fatalf("the catalog error is not shown:\n%s", view)
	}
}

// covers the Minecraft rows belonging to Minecraft only
func TestMinecraftRowsHiddenForOtherGames(t *testing.T) {
	t.Parallel()

	f := minecraftFake()
	form := newCreateForm(context.Background(), f.backend()).(*form)
	profile := form.values()
	for _, key := range []string{"mc-publisher", "mc-version", "eula", "online-mode"} {
		if form.fields[indexOf(t, form.fields, key)].visible(profile) {
			t.Errorf("%s is visible for %s", key, profile["game"])
		}
	}

	game := indexOf(t, form.fields, "game")
	form.fields[game].current = 1
	profile = form.values()
	for _, key := range []string{"mc-publisher", "mc-version", "eula", "online-mode"} {
		if !form.fields[indexOf(t, form.fields, key)].visible(profile) {
			t.Errorf("%s is hidden for minecraft", key)
		}
	}
}

// covers the wizard sending the build, the licence and the premium answer
func TestCreateFormSubmitsMinecraft(t *testing.T) {
	t.Parallel()

	f := minecraftFake()
	form := newCreateForm(context.Background(), f.backend()).(*form)
	loadVersions(t, form, pickMinecraft(t, form))

	form.fields[indexOf(t, form.fields, "name")].input.SetValue("bloques")
	// version 2 (26.2), premium off, licence accepted by default
	form.fields[indexOf(t, form.fields, "mc-version")].current = 1
	form.fields[indexOf(t, form.fields, "online-mode")].current = 1

	done := find[formDoneMsg](t, drain(t, form.apply()))
	if done.err != nil {
		t.Fatalf("create: %v", done.err)
	}
	if f.created.Game != gameMinecraft {
		t.Fatalf("game = %q", f.created.Game)
	}
	if f.created.MinecraftVersion != "26.2" {
		t.Fatalf("version = %q, want 26.2", f.created.MinecraftVersion)
	}
	if f.created.MinecraftPublisher != "paper" {
		t.Fatalf("publisher = %q", f.created.MinecraftPublisher)
	}
	if f.created.EULA != "yes" {
		t.Fatalf("EULA = %q, want the default to be yes", f.created.EULA)
	}
	if f.created.OnlineMode != "no" {
		t.Fatalf("online mode = %q, want the cracked answer", f.created.OnlineMode)
	}
}

package minecraft

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/syberfoxx/gamehost/internal/instance"
)

// playerInstance builds an offline Minecraft instance with no files yet.
func playerInstance(t *testing.T) instance.Instance {
	t.Helper()

	return instance.Instance{
		Name:    "mc",
		Game:    instance.GameMinecraft,
		DataDir: t.TempDir(),
		Minecraft: &instance.MinecraftSettings{
			Publisher:     "fabric",
			Version:       "1.20.1",
			LoaderVersion: "0.15.0",
			OnlineMode:    false,
			Properties:    map[string]string{"white-list": "true"},
		},
	}
}

// covers the UUID an offline-mode server assigns
func TestOfflineUUID(t *testing.T) {
	t.Parallel()

	if got := offlineUUID("Notch"); got != "b50ad385-829d-3141-a216-7e7d7539ba7f" {
		t.Errorf("offlineUUID(Notch) = %q", got)
	}
}

// covers adding and removing both lists
func TestPlayersAddAndRemove(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	inst := playerInstance(t)
	runner := Runner{}

	added, err := runner.AddPlayer(ctx, inst, ListWhitelist, "Steve", 0)
	if err != nil {
		t.Fatalf("AddPlayer(whitelist) error = %v", err)
	}
	if added.UUID != "5627dd98-e6be-3c21-b8a8-e92344183641" {
		t.Errorf("uuid = %q", added.UUID)
	}

	op, err := runner.AddPlayer(ctx, inst, ListOps, "Steve", 0)
	if err != nil {
		t.Fatalf("AddPlayer(ops) error = %v", err)
	}
	if op.Level != DefaultOpLevel {
		t.Errorf("level = %d, want %d", op.Level, DefaultOpLevel)
	}

	body, err := os.ReadFile(filepath.Join(inst.DataDir, WhitelistFile))
	if err != nil {
		t.Fatal(err)
	}
	var whitelist []whitelistEntry
	if err := json.Unmarshal(body, &whitelist); err != nil {
		t.Fatal(err)
	}
	if len(whitelist) != 1 || whitelist[0].Name != "Steve" || whitelist[0].UUID != added.UUID {
		t.Errorf("whitelist = %+v", whitelist)
	}

	lists, err := runner.Players(inst)
	if err != nil {
		t.Fatalf("Players() error = %v", err)
	}
	if !lists.Enabled || len(lists.Whitelist) != 1 || len(lists.Ops) != 1 {
		t.Errorf("lists = %+v", lists)
	}

	removed, err := runner.RemovePlayer(inst, ListWhitelist, "steve")
	if err != nil || !removed {
		t.Fatalf("RemovePlayer(whitelist) = %v, %v", removed, err)
	}
	removed, err = runner.RemovePlayer(inst, ListWhitelist, "steve")
	if err != nil || removed {
		t.Fatalf("RemovePlayer(twice) = %v, %v", removed, err)
	}
}

// covers the name and level refusals
func TestPlayersInvalidInput(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	inst := playerInstance(t)
	runner := Runner{}

	if _, err := runner.AddPlayer(ctx, inst, ListWhitelist, "bad name", 0); !errors.Is(err, instance.ErrInvalid) {
		t.Errorf("AddPlayer(bad name) error = %v", err)
	}
	if _, err := runner.AddPlayer(ctx, inst, ListOps, "Steve", 9); !errors.Is(err, instance.ErrInvalid) {
		t.Errorf("AddPlayer(level) error = %v", err)
	}
	if _, err := runner.AddPlayer(ctx, inst, "friends", "Steve", 0); !errors.Is(err, instance.ErrInvalid) {
		t.Errorf("AddPlayer(list) error = %v", err)
	}
}

// covers a hand-edited empty file
func TestPlayersEmptyFile(t *testing.T) {
	t.Parallel()

	inst := playerInstance(t)
	if err := os.WriteFile(filepath.Join(inst.DataDir, WhitelistFile), []byte("\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lists, err := (Runner{}).Players(inst)
	if err != nil {
		t.Fatalf("Players() error = %v", err)
	}
	if len(lists.Whitelist) != 0 {
		t.Errorf("whitelist = %+v", lists.Whitelist)
	}
	if !strings.Contains("ok", "ok") {
		t.Fatal("unreachable")
	}
}

// covers recalculating both files for another account mode
func TestRewritePlayerUUIDs(t *testing.T) {
	t.Parallel()

	inst := playerInstance(t)
	if err := os.WriteFile(filepath.Join(inst.DataDir, WhitelistFile), []byte(`[{"uuid":"00000000-0000-0000-0000-000000000000","name":"Steve"}]`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inst.DataDir, OpsFile), []byte(`[{"uuid":"11111111-1111-1111-1111-111111111111","name":"Alex","level":4,"bypassesPlayerLimit":false}]`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := (Runner{}).RewritePlayerUUIDs(context.Background(), inst, false); err != nil {
		t.Fatalf("RewritePlayerUUIDs() error = %v", err)
	}
	whitelist, err := readWhitelist(filepath.Join(inst.DataDir, WhitelistFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(whitelist) != 1 || whitelist[0].UUID != "5627dd98-e6be-3c21-b8a8-e92344183641" {
		t.Errorf("whitelist = %+v", whitelist)
	}
	ops, err := readOps(filepath.Join(inst.DataDir, OpsFile))
	if err != nil {
		t.Fatal(err)
	}
	if len(ops) != 1 || ops[0].UUID != "36532b5e-c442-3dbb-a24c-c7e55d0f979a" || ops[0].Level != 4 {
		t.Errorf("ops = %+v", ops)
	}
}

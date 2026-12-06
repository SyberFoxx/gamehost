package minecraft

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/syberfoxx/gamehost/internal/atomicfile"
	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/instance"
)

// Player files the server reads at startup.
const (
	WhitelistFile = "whitelist.json"
	OpsFile       = "ops.json"
	// ListWhitelist and ListOps name the two lists the commands edit.
	ListWhitelist = "whitelist"
	ListOps       = "ops"
	// DefaultOpLevel is a full operator, the same level the server uses for op.
	DefaultOpLevel = 4
)

// whitelistEntry is one line of whitelist.json.
type whitelistEntry struct {
	UUID string `json:"uuid"`
	Name string `json:"name"`
}

// opEntry is one line of ops.json.
type opEntry struct {
	UUID                string `json:"uuid"`
	Name                string `json:"name"`
	Level               int    `json:"level"`
	BypassesPlayerLimit bool   `json:"bypassesPlayerLimit"`
}

// playerNamePattern is the only shape a Minecraft account name has.
var playerNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{1,16}$`)

// Players reads both player lists and the whitelist switch.
func (Runner) Players(inst instance.Instance) (game.Players, error) {
	if inst.Minecraft == nil {
		return game.Players{}, fmt.Errorf("instance %q has no Minecraft build", inst.Name)
	}
	whitelist, err := readWhitelist(filepath.Join(inst.DataDir, WhitelistFile))
	if err != nil {
		return game.Players{}, err
	}
	ops, err := readOps(filepath.Join(inst.DataDir, OpsFile))
	if err != nil {
		return game.Players{}, err
	}

	players := game.Players{
		Enabled: strings.EqualFold(inst.Minecraft.Properties["white-list"], "true"),
	}
	for _, entry := range whitelist {
		players.Whitelist = append(players.Whitelist, game.Player{Name: entry.Name, UUID: entry.UUID})
	}
	for _, entry := range ops {
		players.Ops = append(players.Ops, game.Player{Name: entry.Name, UUID: entry.UUID, Level: entry.Level})
	}
	return players, nil
}

// AddPlayer adds one name to the whitelist or to the ops list.
func (Runner) AddPlayer(ctx context.Context, inst instance.Instance, list, name string, level int) (game.Player, error) {
	name = strings.TrimSpace(name)
	if !playerNamePattern.MatchString(name) {
		return game.Player{}, fmt.Errorf("player name %q must be 1-16 letters, digits or _: %w", name, instance.ErrInvalid)
	}
	switch list {
	case ListWhitelist, ListOps:
	default:
		return game.Player{}, fmt.Errorf("unknown player list %q: %w", list, instance.ErrInvalid)
	}
	if list == ListOps {
		if level == 0 {
			level = DefaultOpLevel
		}
		if level < 1 || level > 4 {
			return game.Player{}, fmt.Errorf("op level %d must be between 1 and 4: %w", level, instance.ErrInvalid)
		}
	}

	uuid, err := playerUUID(ctx, inst, name)
	if err != nil {
		return game.Player{}, err
	}

	if list == ListWhitelist {
		path := filepath.Join(inst.DataDir, WhitelistFile)
		entries, err := readWhitelist(path)
		if err != nil {
			return game.Player{}, err
		}
		entries = upsertWhitelist(entries, whitelistEntry{UUID: uuid, Name: name})
		if err := writeWhitelist(path, entries); err != nil {
			return game.Player{}, err
		}
		return game.Player{Name: name, UUID: uuid}, nil
	}

	path := filepath.Join(inst.DataDir, OpsFile)
	entries, err := readOps(path)
	if err != nil {
		return game.Player{}, err
	}
	entries = upsertOp(entries, opEntry{UUID: uuid, Name: name, Level: level})
	if err := writeOps(path, entries); err != nil {
		return game.Player{}, err
	}
	return game.Player{Name: name, UUID: uuid, Level: level}, nil
}

// RemovePlayer drops one name from the whitelist or the ops list.
func (Runner) RemovePlayer(inst instance.Instance, list, name string) (bool, error) {
	name = strings.TrimSpace(name)
	switch list {
	case ListWhitelist:
		path := filepath.Join(inst.DataDir, WhitelistFile)
		entries, err := readWhitelist(path)
		if err != nil {
			return false, err
		}
		kept, removed := removeWhitelist(entries, name)
		if !removed {
			return false, nil
		}
		return true, writeWhitelist(path, kept)
	case ListOps:
		path := filepath.Join(inst.DataDir, OpsFile)
		entries, err := readOps(path)
		if err != nil {
			return false, err
		}
		kept, removed := removeOp(entries, name)
		if !removed {
			return false, nil
		}
		return true, writeOps(path, kept)
	default:
		return false, fmt.Errorf("unknown player list %q: %w", list, instance.ErrInvalid)
	}
}

// playerUUID is the UUID the server will use for this instance.
func playerUUID(ctx context.Context, inst instance.Instance, name string) (string, error) {
	online := inst.Minecraft != nil && inst.Minecraft.OnlineMode
	return PlayerUUID(ctx, name, online)
}

// PlayerUUID is the UUID the server uses in one account mode: the Mojang
// profile when premium accounts are on, the offline one otherwise.
func PlayerUUID(ctx context.Context, name string, online bool) (string, error) {
	name = strings.TrimSpace(name)
	if !playerNamePattern.MatchString(name) {
		return "", fmt.Errorf("player name %q must be 1-16 letters, digits or _: %w", name, instance.ErrInvalid)
	}
	if !online {
		return offlineUUID(name), nil
	}
	body, err := (HTTPFetcher{}).Get(ctx, "https://api.mojang.com/users/profiles/minecraft/"+url.PathEscape(name))
	if err != nil {
		return "", fmt.Errorf("Mojang does not know the player %q: %w", name, err)
	}
	var profile struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(body, &profile); err != nil {
		return "", fmt.Errorf("decode the Mojang profile of %q: %w", name, err)
	}
	return formatUUID(profile.ID)
}

// RewritePlayerUUIDs recomputes every stored name for one account mode. It
// resolves every name before writing, so a failed lookup leaves both files as
// they were.
func (Runner) RewritePlayerUUIDs(ctx context.Context, inst instance.Instance, online bool) error {
	whitelistPath := filepath.Join(inst.DataDir, WhitelistFile)
	opsPath := filepath.Join(inst.DataDir, OpsFile)
	whitelist, err := readWhitelist(whitelistPath)
	if err != nil {
		return err
	}
	ops, err := readOps(opsPath)
	if err != nil {
		return err
	}
	if len(whitelist) == 0 && len(ops) == 0 {
		return nil
	}

	for i := range whitelist {
		uuid, err := PlayerUUID(ctx, whitelist[i].Name, online)
		if err != nil {
			return fmt.Errorf("rewrite %s: %w", whitelist[i].Name, err)
		}
		whitelist[i].UUID = uuid
	}
	for i := range ops {
		uuid, err := PlayerUUID(ctx, ops[i].Name, online)
		if err != nil {
			return fmt.Errorf("rewrite %s: %w", ops[i].Name, err)
		}
		ops[i].UUID = uuid
	}
	if err := writeWhitelist(whitelistPath, whitelist); err != nil {
		return err
	}
	return writeOps(opsPath, ops)
}

// offlineUUID derives the UUID an offline-mode server assigns to a name.
func offlineUUID(name string) string {
	sum := md5.Sum([]byte("OfflinePlayer:" + name))
	sum[6] = (sum[6] & 0x0f) | 0x30
	sum[8] = (sum[8] & 0x3f) | 0x80
	uuid, _ := formatUUID(hex.EncodeToString(sum[:]))
	return uuid
}

// formatUUID turns the 32 hex digits the APIs use into the dashed form.
func formatUUID(raw string) (string, error) {
	raw = strings.ReplaceAll(strings.TrimSpace(raw), "-", "")
	if len(raw) != 32 {
		return "", fmt.Errorf("uuid %q must have 32 hex digits", raw)
	}
	if _, err := hex.DecodeString(raw); err != nil {
		return "", fmt.Errorf("uuid %q is not hexadecimal: %w", raw, err)
	}
	return raw[0:8] + "-" + raw[8:12] + "-" + raw[12:16] + "-" + raw[16:20] + "-" + raw[20:], nil
}

// readWhitelist reads the file, treating a missing or empty one as no entries.
func readWhitelist(path string) ([]whitelistEntry, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", WhitelistFile, err)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, nil
	}
	var entries []whitelistEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("decode %s: %w", WhitelistFile, err)
	}
	return entries, nil
}

// writeWhitelist sorts the names and replaces the file atomically.
func writeWhitelist(path string, entries []whitelistEntry) error {
	slices.SortFunc(entries, func(left, right whitelistEntry) int {
		return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})
	body, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, append(body, '\n'), 0o644)
}

// readOps reads ops.json, treating a missing or empty file as no entries.
func readOps(path string) ([]opEntry, error) {
	body, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("read %s: %w", OpsFile, err)
	}
	if len(bytes.TrimSpace(body)) == 0 {
		return nil, nil
	}
	var entries []opEntry
	if err := json.Unmarshal(body, &entries); err != nil {
		return nil, fmt.Errorf("decode %s: %w", OpsFile, err)
	}
	return entries, nil
}

// writeOps sorts the names and replaces the file atomically.
func writeOps(path string, entries []opEntry) error {
	slices.SortFunc(entries, func(left, right opEntry) int {
		return strings.Compare(strings.ToLower(left.Name), strings.ToLower(right.Name))
	})
	body, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Replace(path, append(body, '\n'), 0o644)
}

// upsertWhitelist replaces the entry of the same name or appends it.
func upsertWhitelist(entries []whitelistEntry, entry whitelistEntry) []whitelistEntry {
	for i := range entries {
		if strings.EqualFold(entries[i].Name, entry.Name) {
			entries[i] = entry
			return entries
		}
	}
	return append(entries, entry)
}

// removeWhitelist drops one name, reporting whether it was there.
func removeWhitelist(entries []whitelistEntry, name string) ([]whitelistEntry, bool) {
	kept := entries[:0]
	removed := false
	for _, entry := range entries {
		if strings.EqualFold(entry.Name, name) {
			removed = true
			continue
		}
		kept = append(kept, entry)
	}
	return kept, removed
}

// upsertOp replaces the entry of the same name or appends it.
func upsertOp(entries []opEntry, entry opEntry) []opEntry {
	for i := range entries {
		if strings.EqualFold(entries[i].Name, entry.Name) {
			entries[i] = entry
			return entries
		}
	}
	return append(entries, entry)
}

// removeOp drops one name, reporting whether it was there.
func removeOp(entries []opEntry, name string) ([]opEntry, bool) {
	kept := entries[:0]
	removed := false
	for _, entry := range entries {
		if strings.EqualFold(entry.Name, name) {
			removed = true
			continue
		}
		kept = append(kept, entry)
	}
	return kept, removed
}

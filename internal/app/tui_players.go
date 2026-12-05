package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/syberfoxx/gamehost/internal/tui"
)

// lobbyPlayers reads the whitelist and the operators of one instance.
func lobbyPlayers(name string) (tui.Players, error) {
	_, inst, err := loadInstance(name)
	if err != nil {
		return tui.Players{}, err
	}
	store, err := playerStore(inst)
	if err != nil {
		return tui.Players{}, err
	}
	lists, err := store.Players(inst)
	if err != nil {
		return tui.Players{}, err
	}
	out := tui.Players{Enabled: lists.Enabled}
	for _, player := range lists.Whitelist {
		out.Whitelist = append(out.Whitelist, tui.Player{Name: player.Name, UUID: player.UUID})
	}
	for _, player := range lists.Ops {
		out.Ops = append(out.Ops, tui.Player{Name: player.Name, UUID: player.UUID, Level: player.Level})
	}
	return out, nil
}

// lobbyPlayerAdd adds one player to the whitelist or to the operators.
func lobbyPlayerAdd(name, list, player string) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	store, err := playerStore(inst)
	if err != nil {
		return "", err
	}
	release, err := requireStopped(s, inst, "players add")
	if err != nil {
		return "", err
	}
	defer release()

	added, err := store.AddPlayer(context.Background(), inst, list, player, 0)
	if err != nil {
		return "", err
	}
	if list == "ops" {
		return fmt.Sprintf("made %s an operator of %s at level %d", added.Name, inst.Name, added.Level), nil
	}
	return fmt.Sprintf("added %s to the whitelist of %s", added.Name, inst.Name), nil
}

// lobbyPlayerRemove drops one player from a list.
func lobbyPlayerRemove(name, list, player string) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	store, err := playerStore(inst)
	if err != nil {
		return "", err
	}
	release, err := requireStopped(s, inst, "players remove")
	if err != nil {
		return "", err
	}
	defer release()

	removed, err := store.RemovePlayer(inst, list, player)
	if err != nil {
		return "", err
	}
	if !removed {
		return "", fmt.Errorf("%s is not in the %s of %s", player, strings.ToLower(list), inst.Name)
	}
	return fmt.Sprintf("removed %s from the %s of %s", player, strings.ToLower(list), inst.Name), nil
}

// lobbyPlayerWhitelist turns the whitelist switch on or off.
func lobbyPlayerWhitelist(name string, enabled bool) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	release, err := requireStopped(s, inst, "whitelist")
	if err != nil {
		return "", err
	}
	defer release()

	updated, err := setWhitelist(s, inst, enabled)
	if err != nil {
		return "", err
	}
	state := "disabled"
	if enabled {
		state = "enabled"
	}
	return fmt.Sprintf("whitelist %s for %s", state, updated.Name), nil
}

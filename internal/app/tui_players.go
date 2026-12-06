package app

import (
	"context"
	"fmt"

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
	if list == "ops" {
		return addOperator(context.Background(), s, inst, store, player, 0)
	}
	return addWhitelistPlayer(context.Background(), s, inst, store, player)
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
	if list == "ops" {
		return removeOperator(s, inst, store, player)
	}
	return removeWhitelistPlayer(s, inst, store, player)
}

// lobbyPlayerWhitelist turns the whitelist switch on or off.
func lobbyPlayerWhitelist(name string, enabled bool) (string, error) {
	s, inst, err := loadInstance(name)
	if err != nil {
		return "", err
	}
	if runningNow(s, inst) {
		line := "whitelist off"
		if enabled {
			line = "whitelist on"
		}
		if err := sendConsole(inst, line); err != nil {
			return "", err
		}
		return fmt.Sprintf("sent %q to %s", line, inst.Name), nil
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

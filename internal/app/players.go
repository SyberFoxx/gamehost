package app

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/syberfoxx/gamehost/internal/game"
	"github.com/syberfoxx/gamehost/internal/games"
	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/minecraft"
	"github.com/syberfoxx/gamehost/internal/store"
)

// playerStore resolves the whitelist and ops handler of one game.
func playerStore(inst instance.Instance) (game.PlayerStore, error) {
	driver, err := games.Lookup(inst.Game)
	if err != nil {
		return nil, err
	}
	players, ok := driver.Runner.(game.PlayerStore)
	if !ok {
		return nil, fmt.Errorf("%s has no whitelist or ops list", driver.Label)
	}
	return players, nil
}

// runWhitelist lists or edits the whitelist, or turns it on and off.
func runWhitelist(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) < 2 {
		return fmt.Errorf("whitelist needs an instance and a subcommand: list, add, remove, on or off: %w", ErrUsage)
	}
	name, verb := args[0], args[1]

	s, inst, err := loadInstance(name)
	if err != nil {
		return err
	}
	players, err := playerStore(inst)
	if err != nil {
		return err
	}

	switch verb {
	case "list":
		if len(args) != 2 {
			return fmt.Errorf("whitelist list takes only the instance name: %w", ErrUsage)
		}
		lists, err := players.Players(inst)
		if err != nil {
			return err
		}
		return writePlayers(stdout, lists)
	case "add", "remove":
		if len(args) != 3 {
			return fmt.Errorf("whitelist %s needs a player name: %w", verb, ErrUsage)
		}
		player, err := commandPlayer(args[2])
		if err != nil {
			return err
		}
		if runningNow(s, inst) {
			line := "whitelist " + verb + " " + player
			if err := sendConsole(inst, line); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "sent %q to %s\n", line, inst.Name)
			return nil
		}
		release, err := requireStopped(s, inst, "whitelist "+verb)
		if err != nil {
			return err
		}
		defer release()

		if verb == "add" {
			added, err := players.AddPlayer(ctx, inst, minecraft.ListWhitelist, player, 0)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "added %s to the whitelist of %s (%s)\n", added.Name, inst.Name, added.UUID)
			return nil
		}
		removed, err := players.RemovePlayer(inst, minecraft.ListWhitelist, player)
		if err != nil {
			return err
		}
		if !removed {
			return fmt.Errorf("%s is not in the whitelist of %s", player, inst.Name)
		}
		fmt.Fprintf(stdout, "removed %s from the whitelist of %s\n", player, inst.Name)
		return nil
	case "on", "off":
		if len(args) != 2 {
			return fmt.Errorf("whitelist %s takes only the instance name: %w", verb, ErrUsage)
		}
		if runningNow(s, inst) {
			line := "whitelist " + verb
			if err := sendConsole(inst, line); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "sent %q to %s\n", line, inst.Name)
			return nil
		}
		release, err := requireStopped(s, inst, "whitelist "+verb)
		if err != nil {
			return err
		}
		defer release()
		updated, err := setWhitelist(s, inst, verb == "on")
		if err != nil {
			return err
		}
		state := "disabled"
		if verb == "on" {
			state = "enabled"
		}
		fmt.Fprintf(stdout, "whitelist %s for %s\n", state, updated.Name)
		return nil
	default:
		return fmt.Errorf("unknown whitelist subcommand %q (want list, add, remove, on or off): %w", verb, ErrUsage)
	}
}

// runOps lists or edits the server operators.
func runOps(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	fs := newFlagSet("ops", stderr)
	level := fs.Int("level", minecraft.DefaultOpLevel, "operator level, 1-4")
	if err := fs.Parse(reorderFlags(fs, args)); err != nil {
		return usageError(err)
	}
	if fs.NArg() < 2 {
		return fmt.Errorf("ops needs an instance and a subcommand: list, add or remove: %w", ErrUsage)
	}
	name, verb := fs.Arg(0), fs.Arg(1)

	s, inst, err := loadInstance(name)
	if err != nil {
		return err
	}
	players, err := playerStore(inst)
	if err != nil {
		return err
	}

	switch verb {
	case "list":
		if fs.NArg() != 2 {
			return fmt.Errorf("ops list takes only the instance name: %w", ErrUsage)
		}
		lists, err := players.Players(inst)
		if err != nil {
			return err
		}
		return writePlayers(stdout, lists)
	case "add":
		if fs.NArg() != 3 {
			return fmt.Errorf("ops add needs a player name: %w", ErrUsage)
		}
		player, err := commandPlayer(fs.Arg(2))
		if err != nil {
			return err
		}
		if runningNow(s, inst) {
			if *level != minecraft.DefaultOpLevel {
				return fmt.Errorf("--level only applies with the server stopped; the console op is level %d: %w", minecraft.DefaultOpLevel, ErrUsage)
			}
			line := "op " + player
			if err := sendConsole(inst, line); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "sent %q to %s\n", line, inst.Name)
			return nil
		}
		release, err := requireStopped(s, inst, "ops add")
		if err != nil {
			return err
		}
		defer release()

		added, err := players.AddPlayer(ctx, inst, minecraft.ListOps, fs.Arg(2), *level)
		if err != nil {
			return err
		}
		fmt.Fprintf(stdout, "made %s an operator of %s at level %d (%s)\n", added.Name, inst.Name, added.Level, added.UUID)
		return nil
	case "remove":
		if fs.NArg() != 3 {
			return fmt.Errorf("ops remove needs a player name: %w", ErrUsage)
		}
		player, err := commandPlayer(fs.Arg(2))
		if err != nil {
			return err
		}
		if runningNow(s, inst) {
			line := "deop " + player
			if err := sendConsole(inst, line); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "sent %q to %s\n", line, inst.Name)
			return nil
		}
		release, err := requireStopped(s, inst, "ops remove")
		if err != nil {
			return err
		}
		defer release()

		removed, err := players.RemovePlayer(inst, minecraft.ListOps, fs.Arg(2))
		if err != nil {
			return err
		}
		if !removed {
			return fmt.Errorf("%s is not an operator of %s", fs.Arg(2), inst.Name)
		}
		fmt.Fprintf(stdout, "removed %s from the operators of %s\n", fs.Arg(2), inst.Name)
		return nil
	default:
		return fmt.Errorf("unknown ops subcommand %q (want list, add or remove): %w", verb, ErrUsage)
	}
}

// commandPlayer keeps a name safe for one console line.
func commandPlayer(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || strings.ContainsAny(name, " \t\r\n") {
		return "", fmt.Errorf("player name %q cannot be empty or contain spaces: %w", name, ErrUsage)
	}
	return name, nil
}

// setWhitelist stores the switch the server reads at startup.
func setWhitelist(s *store.Store, inst instance.Instance, enabled bool) (instance.Instance, error) {
	opts := optionsOf(inst)
	properties := opts.MinecraftProperties
	if properties == nil {
		properties = map[string]string{}
	}
	properties["white-list"] = strconv.FormatBool(enabled)
	properties["enforce-whitelist"] = strconv.FormatBool(enabled)
	opts.MinecraftProperties = properties
	return applySettings(s, inst, opts)
}

// writePlayers prints both lists and the whitelist state.
func writePlayers(out io.Writer, lists game.Players) error {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	state := "disabled"
	if lists.Enabled {
		state = "enabled"
	}
	fmt.Fprintf(tw, "WHITELIST\t%s\n", state)
	if len(lists.Whitelist) == 0 {
		fmt.Fprintln(tw, "  (none)")
	}
	for _, player := range lists.Whitelist {
		fmt.Fprintf(tw, "  %s\t%s\n", player.Name, player.UUID)
	}
	fmt.Fprintln(tw, "\nOPERATORS")
	if len(lists.Ops) == 0 {
		fmt.Fprintln(tw, "  (none)")
	}
	for _, player := range lists.Ops {
		fmt.Fprintf(tw, "  %s\t%s\tlevel %d\n", player.Name, player.UUID, player.Level)
	}
	return tw.Flush()
}

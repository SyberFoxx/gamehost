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
		var text string
		if verb == "add" {
			text, err = addWhitelistPlayer(ctx, s, inst, players, args[2])
		} else {
			text, err = removeWhitelistPlayer(s, inst, players, args[2])
		}
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, text)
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
		text, err := addOperator(ctx, s, inst, players, fs.Arg(2), *level)
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, text)
		return nil
	case "remove":
		if fs.NArg() != 3 {
			return fmt.Errorf("ops remove needs a player name: %w", ErrUsage)
		}
		text, err := removeOperator(s, inst, players, fs.Arg(2))
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, text)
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

// addWhitelistPlayer adds one name, using the console for the modes where the
// server resolves the right UUID. An offline server stores the offline UUID in
// the file and reloads it: the console add resolves the Mojang profile even
// with online-mode=false, and an offline client would be kicked.
func addWhitelistPlayer(ctx context.Context, s *store.Store, inst instance.Instance, players game.PlayerStore, name string) (string, error) {
	name, err := commandPlayer(name)
	if err != nil {
		return "", err
	}
	if runningNow(s, inst) {
		if inst.Minecraft != nil && !inst.Minecraft.OnlineMode {
			added, err := players.AddPlayer(ctx, inst, minecraft.ListWhitelist, name, 0)
			if err != nil {
				return "", err
			}
			if err := sendConsole(inst, "whitelist reload"); err != nil {
				return "", fmt.Errorf("the offline UUID was stored but the server did not reload it: %w", err)
			}
			return fmt.Sprintf("added %s to the whitelist of %s with its offline UUID (%s) and reloaded it", added.Name, inst.Name, added.UUID), nil
		}
		line := "whitelist add " + name
		if err := sendConsole(inst, line); err != nil {
			return "", err
		}
		return fmt.Sprintf("sent %q to %s", line, inst.Name), nil
	}

	release, err := requireStopped(s, inst, "whitelist add")
	if err != nil {
		return "", err
	}
	defer release()
	added, err := players.AddPlayer(ctx, inst, minecraft.ListWhitelist, name, 0)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("added %s to the whitelist of %s (%s)", added.Name, inst.Name, added.UUID), nil
}

// removeWhitelistPlayer removes one name through the console or the file.
func removeWhitelistPlayer(s *store.Store, inst instance.Instance, players game.PlayerStore, name string) (string, error) {
	name, err := commandPlayer(name)
	if err != nil {
		return "", err
	}
	if runningNow(s, inst) {
		line := "whitelist remove " + name
		if err := sendConsole(inst, line); err != nil {
			return "", err
		}
		return fmt.Sprintf("sent %q to %s", line, inst.Name), nil
	}
	release, err := requireStopped(s, inst, "whitelist remove")
	if err != nil {
		return "", err
	}
	defer release()
	removed, err := players.RemovePlayer(inst, minecraft.ListWhitelist, name)
	if err != nil {
		return "", err
	}
	if !removed {
		return "", fmt.Errorf("%s is not in the whitelist of %s", name, inst.Name)
	}
	return fmt.Sprintf("removed %s from the whitelist of %s", name, inst.Name), nil
}

// addOperator adds one operator. An offline server needs the stopped path: the
// console op stores the Mojang UUID, and an offline player would not match it.
func addOperator(ctx context.Context, s *store.Store, inst instance.Instance, players game.PlayerStore, name string, level int) (string, error) {
	name, err := commandPlayer(name)
	if err != nil {
		return "", err
	}
	if runningNow(s, inst) {
		if inst.Minecraft != nil && !inst.Minecraft.OnlineMode {
			return "", fmt.Errorf("with online-mode=false, stop the server to add %s as an operator: the console stores the Mojang UUID and an offline player would not match it", name)
		}
		if level != 0 && level != minecraft.DefaultOpLevel {
			return "", fmt.Errorf("--level only applies with the server stopped; the console op is level %d: %w", minecraft.DefaultOpLevel, ErrUsage)
		}
		line := "op " + name
		if err := sendConsole(inst, line); err != nil {
			return "", err
		}
		return fmt.Sprintf("sent %q to %s", line, inst.Name), nil
	}
	release, err := requireStopped(s, inst, "ops add")
	if err != nil {
		return "", err
	}
	defer release()
	added, err := players.AddPlayer(ctx, inst, minecraft.ListOps, name, level)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("made %s an operator of %s at level %d (%s)", added.Name, inst.Name, added.Level, added.UUID), nil
}

// removeOperator removes one operator through the console or the file.
func removeOperator(s *store.Store, inst instance.Instance, players game.PlayerStore, name string) (string, error) {
	name, err := commandPlayer(name)
	if err != nil {
		return "", err
	}
	if runningNow(s, inst) {
		line := "deop " + name
		if err := sendConsole(inst, line); err != nil {
			return "", err
		}
		return fmt.Sprintf("sent %q to %s", line, inst.Name), nil
	}
	release, err := requireStopped(s, inst, "ops remove")
	if err != nil {
		return "", err
	}
	defer release()
	removed, err := players.RemovePlayer(inst, minecraft.ListOps, name)
	if err != nil {
		return "", err
	}
	if !removed {
		return "", fmt.Errorf("%s is not an operator of %s", name, inst.Name)
	}
	return fmt.Sprintf("removed %s from the operators of %s", name, inst.Name), nil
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

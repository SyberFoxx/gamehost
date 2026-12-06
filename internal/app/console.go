package app

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/syberfoxx/gamehost/internal/instance"
	"github.com/syberfoxx/gamehost/internal/process"
	"github.com/syberfoxx/gamehost/internal/store"
)

// runningNow reports a server that is up and has a live supervisor process.
func runningNow(s *store.Store, inst instance.Instance) bool {
	state, err := s.LoadState(inst.Name)
	if err != nil {
		return false
	}
	return state.Running() && process.Alive(state.PID)
}

// sendConsole writes one command to the control file the running server reads.
func sendConsole(inst instance.Instance, line string) error {
	console, ok := consoleOf(inst)
	if !ok {
		return fmt.Errorf("%s has no console", inst.Name)
	}
	if err := process.SendControl(console.ConsolePath(inst), line); err != nil {
		return fmt.Errorf("send %q to %s: %w", line, inst.Name, err)
	}
	return nil
}

// runCmd sends one command to the console of a running server.
func runCmd(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) < 2 {
		return fmt.Errorf("cmd needs an instance and a command: %w", ErrUsage)
	}
	_, inst, err := loadInstance(args[0])
	if err != nil {
		return err
	}
	s, err := openStore()
	if err != nil {
		return err
	}
	if !runningNow(s, inst) {
		return fmt.Errorf("%s is not running: start it first", inst.Name)
	}

	line := strings.TrimSpace(strings.Join(args[1:], " "))
	if line == "" {
		return fmt.Errorf("cmd needs a command: %w", ErrUsage)
	}
	if strings.ContainsAny(line, "\r\n") {
		return fmt.Errorf("a console command cannot contain a newline: %w", ErrUsage)
	}
	if err := sendConsole(inst, line); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "sent to %s: %s\n", inst.Name, line)
	return nil
}

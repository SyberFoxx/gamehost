package tui

import (
	"context"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
)

// consoleSentMsg is the answer of one command sent to the server.
type consoleSentMsg struct {
	text string
	err  error
}

// consoleSendMsg carries a command the user confirmed as destructive.
type consoleSendMsg struct {
	command string
}

// console shows the live log and sends commands to a running server.
type console struct {
	parent  context.Context
	ctx     context.Context
	cancel  context.CancelFunc
	logs    LogBackend
	backend ConsoleBackend
	name    string

	source <-chan Event
	seq    int
	lines  []string
	input  textinput.Model

	history    []string
	historyPos int
	note       string
	err        error
	done       bool
	sending    bool
}

// newConsole returns the console of one instance.
func newConsole(ctx context.Context, backend ConsoleBackend, logs LogBackend, item Item) screen {
	input := textinput.New()
	input.Prompt = ""
	input.Placeholder = "whitelist add Steve"
	input.CharLimit = 512

	child, cancel := context.WithCancel(ctx)
	return &console{
		parent:  ctx,
		ctx:     child,
		cancel:  cancel,
		logs:    logs,
		backend: backend,
		name:    item.Name,
		input:   input,
	}
}

// Init starts the log follower and focuses the input.
func (c *console) Init() tea.Cmd {
	return tea.Batch(c.start(), c.input.Focus())
}

// start follows the newest lines of the running server.
func (c *console) start() tea.Cmd {
	if c.cancel != nil {
		c.cancel()
	}
	c.ctx, c.cancel = context.WithCancel(c.parent)
	c.source = c.logs.Follow(c.ctx, c.name, 50)
	c.seq++
	c.lines, c.err, c.done = nil, nil, false
	return c.next()
}

// Update folds the stream, the sent result and the keyboard.
func (c *console) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		c.input.SetWidth(max(12, msg.Width-24))
		return c, nil

	case streamEventMsg:
		if msg.seq != c.seq {
			return c, nil
		}
		if msg.event.Line != "" {
			c.lines = appendLines(c.lines, msg.event.Line)
		}
		if msg.event.Err != nil {
			c.err = msg.event.Err
		}
		if msg.event.Done {
			c.done = true
			return c, nil
		}
		return c, c.next()

	case streamClosedMsg:
		if msg.seq == c.seq {
			c.done = true
		}
		return c, nil

	case consoleSendMsg:
		return c, c.sendNow(msg.command)

	case consoleSentMsg:
		c.sending = false
		if msg.err != nil {
			c.err = msg.err
			return c, reportErr(msg.err)
		}
		c.err = nil
		c.note = msg.text
		return c, nil

	case tea.KeyPressMsg:
		return c, c.key(msg)

	case resumeMsg:
		return c, nil
	}
	return c, nil
}

// key sends, recalls history or leaves.
func (c *console) key(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		if c.cancel != nil {
			c.cancel()
			c.cancel = nil
		}
		return pop()
	case "enter":
		return c.send()
	case "up":
		c.historyBack(-1)
		return nil
	case "down":
		c.historyBack(1)
		return nil
	}
	var cmd tea.Cmd
	c.input, cmd = c.input.Update(msg)
	return cmd
}

// send writes the typed command, asking first when it changes the server in a
// way a typo could hurt.
func (c *console) send() tea.Cmd {
	value := strings.TrimSpace(c.input.Value())
	if value == "" || c.sending {
		return nil
	}
	c.input.Reset()
	c.history = append(c.history, value)
	c.historyPos = len(c.history)

	if dangerousCommand(value) {
		return askConfirm(
			"Send "+value+"?",
			"This changes the running server immediately.",
			func() tea.Msg { return consoleSendMsg{command: value} },
		)
	}
	return c.sendNow(value)
}

// sendNow sends one command the user typed or confirmed.
func (c *console) sendNow(value string) tea.Cmd {
	c.sending = true
	c.note = "sending…"
	backend, name := c.backend, c.name
	return func() tea.Msg {
		text, err := backend.Send(name, value)
		return consoleSentMsg{text: text, err: err}
	}
}

// dangerousCommand reports the commands a typo should not run unattended.
func dangerousCommand(line string) bool {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return false
	}
	switch fields[0] {
	case "stop", "ban", "ban-ip", "kick", "deop", "op", "save-off":
		return true
	case "whitelist":
		return len(fields) > 1 && (fields[1] == "off" || fields[1] == "remove")
	}
	return false
}

// historyBack walks the commands already sent.
func (c *console) historyBack(delta int) {
	if len(c.history) == 0 {
		return
	}
	c.historyPos = min(max(0, c.historyPos+delta), len(c.history))
	if c.historyPos == len(c.history) {
		c.input.Reset()
		return
	}
	c.input.SetValue(c.history[c.historyPos])
}

// next reads one streamed line.
func (c *console) next() tea.Cmd {
	source, seq := c.source, c.seq
	if source == nil {
		return func() tea.Msg { return streamClosedMsg{seq: seq} }
	}
	return func() tea.Msg {
		event, ok := <-source
		if !ok {
			return streamClosedMsg{seq: seq}
		}
		return streamEventMsg{seq: seq, event: event}
	}
}

// View draws the live tail and the input line.
func (c *console) View(width, height int) string {
	c.input.SetWidth(max(12, width-24))

	head := titleStyle.Render("Console · "+c.name) +
		"   " + dimStyle.Render("gamehost cmd "+c.name)
	rows := max(4, streamRows(height)-4)
	visible := tailWindow(c.lines, rows, 0)
	lines := make([]string, 0, len(visible))
	for _, line := range visible {
		lines = append(lines, clip(line, width))
	}

	body := head + "\n\n" + strings.Join(lines, "\n")
	if len(lines) == 0 {
		if c.done {
			body += dimStyle.Render("no log yet; start the server first")
		} else {
			body += dimStyle.Render("waiting for the first line…")
		}
	}
	body += "\n\n" + selectedStyle.Render("› ") + c.input.View()
	switch {
	case c.err != nil:
		body += "\n" + errorStyle.Render(c.err.Error())
	case c.note != "":
		body += "\n" + dimStyle.Render(c.note)
	}
	body += "\n" + dimStyle.Render("enter send    ↑↓ history    esc back    ? help")
	return clipBlock(box(body, width), width)
}

// Keys describes the console shortcuts.
func (c *console) Keys() []KeyHelp {
	return []KeyHelp{
		{"enter", "send the typed command", "gamehost cmd " + c.name},
		{"↑ ↓", "recall a command already sent", ""},
		{"esc", "leave the console", "gamehost logs " + c.name + " -f"},
	}
}

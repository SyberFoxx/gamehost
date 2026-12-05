package tui

import (
	"context"
	"strconv"

	tea "charm.land/bubbletea/v2"
)

// playersMsg carries both player lists and the whitelist state.
type playersMsg struct {
	lists Players
	err   error
}

// removePlayerMsg asks the screen to drop one player the user confirmed.
type removePlayerMsg struct {
	list string
	name string
}

// players manages the whitelist and the operators of one Minecraft server.
type players struct {
	ctx     context.Context
	backend PlayerBackend
	item    Item

	lists  Players
	rows   []playerRow
	cursor int
	err    string
	busy   bool
}

// playerRow is one selectable line of the two lists.
type playerRow struct {
	list   string
	player Player
}

// newPlayers returns the player screen of one instance.
func newPlayers(ctx context.Context, backend PlayerBackend, item Item) screen {
	return &players{ctx: ctx, backend: backend, item: item}
}

// Init loads both lists.
func (p *players) Init() tea.Cmd { return p.load() }

// load reads the files away from the UI loop.
func (p *players) load() tea.Cmd {
	backend, name := p.backend, p.item.Name
	return func() tea.Msg {
		lists, err := backend.List(name)
		return playersMsg{lists: lists, err: err}
	}
}

// Update folds the lists and the action results.
func (p *players) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return p, p.key(msg)

	case resumeMsg:
		return p, p.load()

	case playersMsg:
		p.busy = false
		if msg.err != nil {
			p.err = msg.err.Error()
			return p, reportErr(msg.err)
		}
		p.err = ""
		p.lists = msg.lists
		p.rebuild()
		return p, nil

	case resultMsg:
		p.busy = false
		if msg.err != nil {
			p.err = msg.err.Error()
			return p, reportErr(msg.err)
		}
		return p, tea.Batch(report("%s", msg.text), p.load())

	case removePlayerMsg:
		return p, p.runRemove(msg.list, msg.name)
	}
	return p, nil
}

// rebuild flattens both lists into rows, keeping the cursor inside.
func (p *players) rebuild() {
	p.rows = p.rows[:0]
	for _, player := range p.lists.Whitelist {
		p.rows = append(p.rows, playerRow{list: listWhitelist, player: player})
	}
	for _, player := range p.lists.Ops {
		p.rows = append(p.rows, playerRow{list: listOps, player: player})
	}
	if len(p.rows) == 0 {
		p.cursor = 0
		return
	}
	p.cursor = min(max(0, p.cursor), len(p.rows)-1)
}

// List names as the backend spells them.
const (
	listWhitelist = "whitelist"
	listOps       = "ops"
)

// key opens a form, toggles the whitelist or asks before removing.
func (p *players) key(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		if p.busy {
			return nil
		}
		return pop()
	case "w", "a", "n":
		return p.add(listWhitelist)
	case "o":
		return p.add(listOps)
	case "t":
		return p.toggle()
	case "r":
		if p.busy {
			return nil
		}
		p.busy = true
		return p.load()
	case "up", "k":
		p.move(-1)
	case "down", "j":
		p.move(1)
	case "d", "delete":
		return p.remove()
	}
	return nil
}

// add opens the form for a player name.
func (p *players) add(list string) tea.Cmd {
	if p.busy {
		return nil
	}
	label, help := "Player", "the Minecraft name, 1-16 letters, digits or _"
	if list == listOps {
		label = "Operator"
		help = "the player becomes a full operator (level 4)"
	}
	backend, name := p.backend, p.item.Name
	return push(&form{
		ctx:   p.ctx,
		title: "Add " + label + " · " + name,
		cli:   "gamehost " + list + " " + name + " add",
		fields: []formField{
			textField("player", label, help, ""),
		},
		submit: func(values map[string]string) (string, screen, error) {
			player := values["player"]
			if list == listOps {
				text, err := backend.AddOp(name, player)
				return text, nil, err
			}
			text, err := backend.AddWhitelist(name, player)
			return text, nil, err
		},
	})
}

// toggle turns the whitelist on or off.
func (p *players) toggle() tea.Cmd {
	if p.busy {
		return nil
	}
	p.busy = true
	backend, name := p.backend, p.item.Name
	enabled := !p.lists.Enabled
	return func() tea.Msg {
		text, err := backend.Whitelist(name, enabled)
		return resultMsg{text: text, err: err}
	}
}

// remove asks before dropping the selected player.
func (p *players) remove() tea.Cmd {
	if p.busy || p.cursor < 0 || p.cursor >= len(p.rows) {
		return nil
	}
	row := p.rows[p.cursor]
	kind := "the whitelist"
	if row.list == listOps {
		kind = "the operators"
	}
	return askConfirm(
		"Remove "+row.player.Name+" from "+kind+"?",
		"The server must be stopped, and the change applies on the next start.",
		func() tea.Msg { return removePlayerMsg{list: row.list, name: row.player.Name} },
	)
}

// runRemove drops one player the user confirmed.
func (p *players) runRemove(list, name string) tea.Cmd {
	if p.busy {
		return nil
	}
	p.busy = true
	backend, instance := p.backend, p.item.Name
	return func() tea.Msg {
		text, err := backend.Remove(instance, list, name)
		return resultMsg{text: text, err: err}
	}
}

// move walks the rows.
func (p *players) move(delta int) {
	if len(p.rows) == 0 {
		return
	}
	p.cursor = min(max(0, p.cursor+delta), len(p.rows)-1)
}

// View draws both sections.
func (p *players) View(width, _ int) string {
	head := titleStyle.Render("Players · "+p.item.Name) +
		"   " + dimStyle.Render("gamehost whitelist "+p.item.Name)

	state := "disabled"
	if p.lists.Enabled {
		state = "enabled"
	}
	body := head + "\n\n"
	body += dimStyle.Render("whitelist ("+state+")") + "\n"
	if len(p.lists.Whitelist) == 0 {
		body += dimStyle.Render("  (none)") + "\n"
	}
	for i, player := range p.lists.Whitelist {
		body += p.rowView(i, player.Name) + "\n"
	}
	body += "\n" + dimStyle.Render("operators") + "\n"
	if len(p.lists.Ops) == 0 {
		body += dimStyle.Render("  (none)") + "\n"
	}
	offset := len(p.lists.Whitelist)
	for i, player := range p.lists.Ops {
		body += p.rowView(offset+i, player.Name+" · level "+strconv.Itoa(player.Level)) + "\n"
	}

	if p.err != "" {
		body += "\n" + errorStyle.Render(p.err)
	}
	if p.busy {
		body += "\n" + dimStyle.Render("working…")
	}
	body += "\n" + dimStyle.Render("↑↓ move    w whitelist    o op    t toggle    d remove    r reload    esc back    ? help")
	return clipBlock(box(body, width), width)
}

// rowView draws one name with its selection marker.
func (p *players) rowView(index int, label string) string {
	if index == p.cursor {
		return selectedStyle.Render("› " + label)
	}
	return "  " + label
}

// Keys describes the player shortcuts.
func (p *players) Keys() []KeyHelp {
	return []KeyHelp{
		{"w", "add a whitelisted player", "gamehost whitelist " + p.item.Name + " add"},
		{"o", "make a player an operator", "gamehost ops " + p.item.Name + " add"},
		{"t", "turn the whitelist on or off", "gamehost whitelist " + p.item.Name + " on|off"},
		{"d", "remove the selected player", "gamehost whitelist " + p.item.Name + " remove"},
		{"r", "reload both lists", "gamehost whitelist " + p.item.Name + " list"},
	}
}

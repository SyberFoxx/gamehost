package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// modsMsg carries the mod list of one instance.
type modsMsg struct {
	list Mods
	err  error
}

// removeModMsg asks the screen to drop one id the user already confirmed.
type removeModMsg struct {
	ref      string
	workshop bool
}

// installSearchMsg asks the search screen to install one hit.
type installSearchMsg struct {
	ref string
}

// installedSearchMsg is the answer of one install from the search screen.
type installedSearchMsg struct {
	text string
	err  error
}

// mods lists workshop items, mod ids or the jars of a mods folder.
type mods struct {
	ctx     context.Context
	backend ModsBackend
	item    Item

	list   Mods
	rows   []modRow
	cursor int
	err    string
	notice string
	busy   bool
}

// modRow is one selectable line of the list.
type modRow struct {
	ref      string
	workshop bool
	label    string
}

// newMods returns the mod screen of one instance.
func newMods(ctx context.Context, backend ModsBackend, item Item) screen {
	return &mods{ctx: ctx, backend: backend, item: item}
}

// Init loads the list.
func (m *mods) Init() tea.Cmd { return m.load() }

// load reads the list away from the UI loop.
func (m *mods) load() tea.Cmd {
	backend, name := m.backend, m.item.Name
	return func() tea.Msg {
		list, err := backend.List(name)
		return modsMsg{list: list, err: err}
	}
}

// Update folds the list and the action results.
func (m *mods) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		return m, m.key(msg)

	case resumeMsg:
		return m, m.load()

	case modsMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, reportErr(msg.err)
		}
		m.err = ""
		m.list = msg.list
		m.rebuild()
		if m.list.Folder && m.list.Updates {
			// The check runs behind the list, so opening the screen stays fast.
			return m, m.noticeUpdates()
		}
		return m, nil

	case resultMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, reportErr(msg.err)
		}
		return m, tea.Batch(report("%s", msg.text), m.load())

	case removeModMsg:
		return m, m.runRemove(msg.ref, msg.workshop)

	case modUpdatesNoticeMsg:
		if msg.count == 0 {
			m.notice = ""
		} else {
			m.notice = fmt.Sprintf("%d update(s) available · u", msg.count)
		}
		return m, nil
	}
	return m, nil
}

// rebuild turns the loaded list into rows, keeping the cursor inside.
func (m *mods) rebuild() {
	m.rows = m.rows[:0]
	if m.list.Folder {
		for _, file := range m.list.Files {
			m.rows = append(m.rows, modRow{
				ref:   file.File,
				label: modFileLabel(file),
			})
		}
	} else {
		for _, id := range m.list.Workshop {
			m.rows = append(m.rows, modRow{ref: id, workshop: true, label: id})
		}
		for _, id := range m.list.Enabled {
			m.rows = append(m.rows, modRow{ref: id, label: id})
		}
	}
	m.clamp()
}

// modFileLabel is the line a person reads for one mod.
func modFileLabel(file ModFile) string {
	return fmt.Sprintf("%s  %s  %s  %s",
		dashValue(file.File), dashValue(file.Version), dashValue(file.Side), dashValue(file.Status))
}

// dashValue keeps an empty cell readable.
func dashValue(value string) string {
	if value == "" {
		return "—"
	}
	return value
}

// key opens a form, removes a row or moves.
func (m *mods) key(msg tea.KeyPressMsg) tea.Cmd {
	switch msg.String() {
	case "esc", "q":
		// An action in flight owns the screen: leaving now would drop its
		// answer on whatever is visible next.
		if m.busy {
			return nil
		}
		return pop()
	case "a", "n":
		if m.list.Folder {
			return m.addFolder()
		}
		return m.add(false)
	case "w":
		if m.list.Folder {
			return nil
		}
		return m.add(true)
	case "s":
		if m.list.Folder && m.list.Search {
			return m.search()
		}
	case "u":
		if m.list.Folder && m.list.Updates {
			return m.updates()
		}
	case "i":
		if m.list.Folder && m.list.Import {
			return m.importPack()
		}
	case "r":
		if m.busy {
			return nil
		}
		m.busy = true
		return m.load()
	case "up", "k":
		m.move(-1)
	case "down", "j":
		m.move(1)
	case "d", "delete":
		return m.remove()
	}
	return nil
}

// add opens the form for a mod id or a workshop item.
func (m *mods) add(workshop bool) tea.Cmd {
	if m.busy {
		return nil
	}
	label, help, key := "Mod id", "the name the server loads, for example Hydrocraft or workshop-1234567890", "mod"
	if workshop {
		label = "Workshop item"
		help = "the numeric id from the Steam Workshop URL"
		key = "workshop"
	}
	backend, name := m.backend, m.item.Name
	return push(&form{
		ctx:   m.ctx,
		title: "Add " + key + " · " + name,
		cli:   "gamehost mods add " + name,
		fields: []formField{
			textField("id", label, help, ""),
		},
		submit: func(values map[string]string) (string, screen, error) {
			text, err := backend.Add(name, values["id"], "", workshop)
			return text, nil, err
		},
	})
}

// addFolder opens the form for a mod index entry, a local jar or a folder mod.
func (m *mods) addFolder() tea.Cmd {
	if m.busy {
		return nil
	}
	backend, name := m.backend, m.item.Name
	hint := m.list.AddHint
	if hint == "" {
		hint = "a Modrinth slug or URL, or the path of a jar"
	}
	fields := []formField{textField("ref", "Mod", hint, "")}
	if m.list.Versions {
		fields = append(fields, textField("version", "Version", "an exact version, empty takes the newest release", ""))
	}
	return push(&form{
		ctx:    m.ctx,
		title:  "Add mod · " + name,
		cli:    "gamehost mods add " + name,
		fields: fields,
		submit: func(values map[string]string) (string, screen, error) {
			ref := strings.TrimSpace(values["ref"])
			if ref == "" {
				return "", nil, fmt.Errorf("type a mod")
			}
			text, err := backend.Add(name, ref, strings.TrimSpace(values["version"]), false)
			return text, nil, err
		},
	})
}

// search asks what to look for and opens the results.
func (m *mods) search() tea.Cmd {
	if m.busy {
		return nil
	}
	backend, name := m.backend, m.item.Name
	return push(&form{
		ctx:   m.ctx,
		title: "Search mods · " + name,
		cli:   "gamehost mods search " + name,
		fields: []formField{
			textField("query", "Search", "the name or what the mod does", ""),
		},
		submit: func(values map[string]string) (string, screen, error) {
			query := strings.TrimSpace(values["query"])
			if query == "" {
				return "", nil, fmt.Errorf("type what to search")
			}
			choices, err := backend.Search(name, query)
			if err != nil {
				return "", nil, err
			}
			return "", newModSearch(m.ctx, backend, m.item, query, choices), nil
		},
	})
}

// noticeUpdates counts the jars with a newer published build, in the
// background, so the table appears without waiting for Modrinth.
func (m *mods) noticeUpdates() tea.Cmd {
	backend, name := m.backend, m.item.Name
	return func() tea.Msg {
		updates, err := backend.Outdated(name)
		if err != nil {
			return modUpdatesNoticeMsg{}
		}
		count := 0
		for _, update := range updates {
			if update.Status == "update" {
				count++
			}
		}
		return modUpdatesNoticeMsg{count: count}
	}
}

// updates opens the read-only report of newer published builds.
func (m *mods) updates() tea.Cmd {
	if m.busy {
		return nil
	}
	return push(newModUpdates(m.ctx, m.backend, m.item))
}

// importPack opens the form for one .mrpack.
func (m *mods) importPack() tea.Cmd {
	if m.busy {
		return nil
	}
	backend, name := m.backend, m.item.Name
	return push(&form{
		ctx:   m.ctx,
		title: "Import pack · " + name,
		cli:   "gamehost mods import " + name,
		fields: []formField{
			textField("pack", "Pack", "the .mrpack a friend gave you", ""),
		},
		submit: func(values map[string]string) (string, screen, error) {
			path := strings.TrimSpace(values["pack"])
			if path == "" {
				return "", nil, fmt.Errorf("type the pack path")
			}
			text, err := backend.Import(name, path)
			return text, nil, err
		},
	})
}

// remove asks before dropping the selected row.
func (m *mods) remove() tea.Cmd {
	if m.busy || m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	row := m.rows[m.cursor]
	name := m.item.Name
	if m.list.Folder {
		return askConfirm(
			"Remove "+row.ref+"?",
			"The server must be stopped, and the mod will not load on "+name+".",
			func() tea.Msg { return removeModMsg{ref: row.ref} },
		)
	}
	kind := "mod"
	if row.workshop {
		kind = "workshop item"
	}
	return askConfirm(
		"Remove "+kind+" "+row.ref+"?",
		"The server must be stopped, and the mod will not load on "+name+".",
		func() tea.Msg { return removeModMsg{ref: row.ref, workshop: row.workshop} },
	)
}

// runRemove drops one row the user confirmed.
func (m *mods) runRemove(ref string, workshop bool) tea.Cmd {
	if m.busy {
		return nil
	}
	m.busy = true
	backend, name := m.backend, m.item.Name
	return func() tea.Msg {
		text, err := backend.Remove(name, ref, workshop)
		return resultMsg{text: text, err: err}
	}
}

// move walks the list.
func (m *mods) move(delta int) {
	if len(m.rows) == 0 {
		return
	}
	m.cursor = min(max(0, m.cursor+delta), len(m.rows)-1)
}

// clamp keeps the cursor inside a reloaded list.
func (m *mods) clamp() {
	if len(m.rows) == 0 {
		m.cursor = 0
		return
	}
	m.cursor = min(max(0, m.cursor), len(m.rows)-1)
}

// View draws the sections of an id list or the jar table.
func (m *mods) View(width, _ int) string {
	head := titleStyle.Render("Mods · "+m.item.Name) + "   " + dimStyle.Render("gamehost mods list "+m.item.Name)

	body := head + "\n\n"
	if m.list.Folder {
		body += dimStyle.Render("file  version  side  status") + "\n"
		if len(m.rows) == 0 {
			body += dimStyle.Render("  (no mods installed)") + "\n"
		}
		for i, row := range m.rows {
			body += m.rowView(i, row.label) + "\n"
		}
		if m.notice != "" {
			body += "\n" + dimStyle.Render(m.notice) + "\n"
		}
	} else {
		body += dimStyle.Render("workshop items") + "\n"
		if len(m.list.Workshop) == 0 {
			body += dimStyle.Render("  (none)") + "\n"
		}
		for i, id := range m.list.Workshop {
			body += m.rowView(i, id) + "\n"
		}
		body += "\n" + dimStyle.Render("mods") + "\n"
		if len(m.list.Enabled) == 0 {
			body += dimStyle.Render("  (none)") + "\n"
		}
		offset := len(m.list.Workshop)
		for i, id := range m.list.Enabled {
			body += m.rowView(offset+i, id) + "\n"
		}
	}

	if m.err != "" {
		body += "\n" + errorStyle.Render(m.err)
	}
	body += "\n" + m.footer()
	return clipBlock(box(body, width), width)
}

// rowView draws one line with its selection marker.
func (m *mods) rowView(index int, label string) string {
	if index == m.cursor {
		return selectedStyle.Render("› " + label)
	}
	return "  " + label
}

// footer is the key line.
// footer lists the shortcuts the loaded game actually has.
func (m *mods) footer() string {
	if m.busy {
		return dimStyle.Render("working…")
	}
	if m.list.Folder {
		parts := []string{"↑↓ move", "a add"}
		if m.list.Search {
			parts = append(parts, "s search")
		}
		if m.list.Updates {
			parts = append(parts, "u updates")
		}
		if m.list.Import {
			parts = append(parts, "i import")
		}
		parts = append(parts, "d remove", "r reload", "esc back", "? help")
		return dimStyle.Render(strings.Join(parts, "    "))
	}
	return dimStyle.Render("↑↓ move    a add mod    w add workshop    d remove    r reload    esc back    ? help")
}

// Keys describes the mod shortcuts.
func (m *mods) Keys() []KeyHelp {
	if m.list.Folder {
		add := "add a mod from Modrinth or a jar"
		if !m.list.Versions {
			add = "add a mod from a .zip or a folder"
		}
		keys := []KeyHelp{{"a", add, "gamehost mods add " + m.item.Name}}
		if m.list.Search {
			keys = append(keys, KeyHelp{"s", "search the mod index", "gamehost mods search " + m.item.Name})
		}
		if m.list.Updates {
			keys = append(keys, KeyHelp{"u", "check for newer builds", "gamehost mods outdated " + m.item.Name})
		}
		if m.list.Import {
			keys = append(keys, KeyHelp{"i", "import a .mrpack", "gamehost mods import " + m.item.Name})
		}
		return append(keys,
			KeyHelp{"d", "remove the selected mod", "gamehost mods remove " + m.item.Name},
			KeyHelp{"r", "reload the list", "gamehost mods list " + m.item.Name},
		)
	}
	return []KeyHelp{
		{"a", "add a mod id", "gamehost mods add " + m.item.Name},
		{"w", "add a workshop item", "gamehost mods add " + m.item.Name + " --workshop"},
		{"d", "remove the selected id", "gamehost mods remove " + m.item.Name},
		{"r", "reload the list", "gamehost mods list " + m.item.Name},
	}
}

// modSearch shows the Modrinth hits of one query and installs the selected one.
type modSearch struct {
	ctx     context.Context
	backend ModsBackend
	item    Item
	query   string

	choices []ModChoice
	cursor  int
	err     string
	busy    bool
}

// newModSearch returns the results screen of one query.
func newModSearch(ctx context.Context, backend ModsBackend, item Item, query string, choices []ModChoice) screen {
	return &modSearch{ctx: ctx, backend: backend, item: item, query: query, choices: choices}
}

// Init has nothing to load: the form already fetched the results.
func (s *modSearch) Init() tea.Cmd { return nil }

// Update moves, installs or leaves.
func (s *modSearch) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "q":
			if s.busy {
				return s, nil
			}
			return s, closeSearch()
		case "up", "k":
			s.move(-1)
		case "down", "j":
			s.move(1)
		case "enter":
			if s.busy || len(s.choices) == 0 {
				return s, nil
			}
			choice := s.choices[s.cursor]
			return s, askConfirm(
				"Install "+choice.Slug+"?",
				"The server must be stopped, and its dependencies will be installed too.",
				func() tea.Msg { return installSearchMsg{ref: choice.Slug} },
			)
		}

	case installSearchMsg:
		return s, s.install(msg.ref)

	case installedSearchMsg:
		s.busy = false
		if msg.err != nil {
			s.err = msg.err.Error()
			return s, reportErr(msg.err)
		}
		return s, tea.Batch(report("%s", msg.text), closeSearch())
	}
	return s, nil
}

// install adds the selected hit through the same backend the form uses.
func (s *modSearch) install(ref string) tea.Cmd {
	if s.busy {
		return nil
	}
	s.busy = true
	backend, name := s.backend, s.item.Name
	return func() tea.Msg {
		text, err := backend.Add(name, ref, "", false)
		return installedSearchMsg{text: text, err: err}
	}
}

// move walks the results.
func (s *modSearch) move(delta int) {
	if len(s.choices) == 0 {
		return
	}
	s.cursor = min(max(0, s.cursor+delta), len(s.choices)-1)
}

// closeSearch closes the results and the query form that opened them.
func closeSearch() tea.Cmd {
	return tea.Batch(pop(), pop())
}

// View draws the results.
func (s *modSearch) View(width, _ int) string {
	head := titleStyle.Render("Search · "+s.query+" · "+s.item.Name) +
		"   " + dimStyle.Render("gamehost mods search "+s.item.Name)

	body := head + "\n\n" + dimStyle.Render("slug  name  side  downloads") + "\n"
	if len(s.choices) == 0 {
		body += dimStyle.Render("  (no mods found)") + "\n"
	}
	for i, choice := range s.choices {
		line := fmt.Sprintf("%s  %s  %s  %d", choice.Slug, choice.Name, choice.Side, choice.Downloads)
		if i == s.cursor {
			body += selectedStyle.Render("› "+line) + "\n"
		} else {
			body += "  " + line + "\n"
		}
	}

	if s.err != "" {
		body += "\n" + errorStyle.Render(s.err)
	}
	if s.busy {
		body += "\n" + dimStyle.Render("working…")
	}
	body += "\n" + dimStyle.Render("↑↓ move    enter install    esc back    ? help")
	return clipBlock(box(body, width), width)
}

// Keys describes the search shortcuts.
func (s *modSearch) Keys() []KeyHelp {
	return []KeyHelp{
		{"enter", "install the selected mod", "gamehost mods add " + s.item.Name},
		{"esc", "close the results", "gamehost mods list " + s.item.Name},
	}
}

// modUpdatesMsg carries the outdated report of one instance.
type modUpdatesMsg struct {
	updates []ModUpdate
	err     error
}

// modUpdates lists every installed jar next to the newest published build.
type modUpdates struct {
	ctx     context.Context
	backend ModsBackend
	item    Item

	updates []ModUpdate
	err     string
	busy    bool
}

// newModUpdates returns the read-only update report of one instance.
func newModUpdates(ctx context.Context, backend ModsBackend, item Item) screen {
	return &modUpdates{ctx: ctx, backend: backend, item: item, busy: true}
}

// Init loads the report.
func (m *modUpdates) Init() tea.Cmd { return m.load() }

// load asks the backend away from the UI loop.
func (m *modUpdates) load() tea.Cmd {
	backend, name := m.backend, m.item.Name
	return func() tea.Msg {
		updates, err := backend.Outdated(name)
		return modUpdatesMsg{updates: updates, err: err}
	}
}

// Update folds the report and the keys.
func (m *modUpdates) Update(msg tea.Msg) (screen, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		switch msg.String() {
		case "esc", "q":
			if m.busy {
				return m, nil
			}
			return m, pop()
		case "r":
			if m.busy {
				return m, nil
			}
			m.busy = true
			return m, m.load()
		}

	case modUpdatesMsg:
		m.busy = false
		if msg.err != nil {
			m.err = msg.err.Error()
			return m, reportErr(msg.err)
		}
		m.updates = msg.updates
		return m, nil
	}
	return m, nil
}

// View draws one line per jar with what could replace it.
func (m *modUpdates) View(width, _ int) string {
	head := titleStyle.Render("Mod updates · "+m.item.Name) +
		"   " + dimStyle.Render("gamehost mods outdated "+m.item.Name)

	body := head + "\n\n" + dimStyle.Render("file  current  latest  channel  status") + "\n"
	if len(m.updates) == 0 && !m.busy {
		body += dimStyle.Render("  (no mods installed)") + "\n"
	}
	for _, update := range m.updates {
		body += fmt.Sprintf("  %s  %s  %s  %s  %s\n",
			dashValue(update.File), dashValue(update.Current), dashValue(update.Latest),
			dashValue(update.Channel), dashValue(update.Status))
	}
	if m.err != "" {
		body += "\n" + errorStyle.Render(m.err)
	}
	if m.busy {
		body += "\n" + dimStyle.Render("reading Modrinth…")
	}
	body += "\n" + dimStyle.Render("r reload    esc back    ? help")
	return clipBlock(box(body, width), width)
}

// Keys describes the update report shortcuts.
func (m *modUpdates) Keys() []KeyHelp {
	return []KeyHelp{
		{"r", "check again", "gamehost mods outdated " + m.item.Name},
		{"esc", "close the report", "gamehost mods list " + m.item.Name},
	}
}

// modUpdatesNoticeMsg carries the update count shown under the jar table.
type modUpdatesNoticeMsg struct {
	count int
}

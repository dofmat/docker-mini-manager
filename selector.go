package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type inventoryLoadedMsg struct {
	containers []Container
	groups     []ComposeGroup
	usage      dockerDiskUsage
	err        error
}

type containerActionDoneMsg struct {
	name   string
	action string
	err    error
}

type groupActionDoneMsg struct {
	name   string
	action string
	err    error
}

type containerRunningMsg struct {
	container Container
	running   bool
	err       error
}

type shellOpenedMsg struct {
	container Container
	shell     string
	err       error
}

type selectorRowKind int

const (
	rowGroup selectorRowKind = iota
	rowContainer
)

type selectorRow struct {
	kind      selectorRowKind
	groupName string
	container *Container
	group     *ComposeGroup
}

type selectorAction struct {
	logs    []Container
	details *Container
	tools   bool
}

type selectorModel struct {
	containers []Container
	groups     []ComposeGroup
	rows       []selectorRow
	cursor     int
	scrollTop  int
	selected   map[string]bool
	collapsed  map[string]bool
	filter     string
	filtering  bool
	status     string
	usage      dockerDiskUsage
	width      int
	height     int
}

func newSelector(cs []Container) selectorModel {
	state, _ := loadSelectorState()
	collapsed := state.CollapsedGroups
	if collapsed == nil {
		collapsed = make(map[string]bool)
	}

	m := selectorModel{
		containers: cs,
		groups:     listComposeGroups(cs),
		selected:   make(map[string]bool),
		collapsed:  collapsed,
	}
	m.ensureGroupCollapseDefaults()
	m.rebuildRows()
	return m
}

func (m *selectorModel) ensureGroupCollapseDefaults() {
	for _, group := range m.groups {
		if _, ok := m.collapsed[group.Name]; !ok {
			m.collapsed[group.Name] = true
		}
	}
}

func (m selectorModel) saveCollapsedState() error {
	copy := make(map[string]bool, len(m.collapsed))
	for name, collapsed := range m.collapsed {
		copy[name] = collapsed
	}
	return saveSelectorState(selectorState{CollapsedGroups: copy})
}

func (m selectorModel) Init() tea.Cmd { return nil }

func loadInventoryCmd() tea.Cmd {
	return func() tea.Msg {
		containers, err := listContainers()
		if err != nil {
			return inventoryLoadedMsg{err: err}
		}
		usage, err := dockerSystemUsage()
		if err != nil {
			return inventoryLoadedMsg{err: err}
		}
		return inventoryLoadedMsg{containers: containers, groups: listComposeGroups(containers), usage: usage}
	}
}

func startContainerCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return containerActionDoneMsg{name: name, action: "start", err: startContainer(name)}
	}
}

func stopContainerCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return containerActionDoneMsg{name: name, action: "stop", err: stopContainer(name)}
	}
}

func restartContainerCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return containerActionDoneMsg{name: name, action: "restart", err: restartContainer(name)}
	}
}

func startGroupCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return groupActionDoneMsg{name: name, action: "start", err: startComposeGroup(name)}
	}
}

func stopGroupCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return groupActionDoneMsg{name: name, action: "stop", err: stopComposeGroup(name)}
	}
}

func restartGroupCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return groupActionDoneMsg{name: name, action: "restart", err: restartComposeGroup(name)}
	}
}

func containerRunningCmd(name string) tea.Cmd {
	return func() tea.Msg {
		running, err := isContainerRunning(name)
		return containerRunningMsg{container: Container{Name: name, State: "running"}, running: running, err: err}
	}
}

func openShellCmd(c Container) tea.Cmd {
	return func() tea.Msg {
		shell, err := openExternalShell(c.Name)
		return shellOpenedMsg{container: c, shell: shell, err: err}
	}
}

func (m *selectorModel) rebuildRows() {
	rows := make([]selectorRow, 0, len(m.containers)+len(m.groups)+1)
	seen := make(map[string]bool)
	for i := range m.groups {
		group := &m.groups[i]
		matched := m.matchesGroup(group.Name)
		for j := range group.Containers {
			container := &group.Containers[j]
			seen[container.Name] = true
			if m.matchesContainer(container) {
				matched = true
			}
		}
		if !matched {
			continue
		}
		rows = append(rows, selectorRow{kind: rowGroup, groupName: group.Name, group: group})
		if m.collapsed[group.Name] {
			continue
		}
		for j := range group.Containers {
			container := &group.Containers[j]
			if !m.matchesContainer(container) {
				continue
			}
			rows = append(rows, selectorRow{kind: rowContainer, groupName: group.Name, container: container})
		}
	}

	var standalone []Container
	for _, c := range m.containers {
		if !seen[c.Name] {
			standalone = append(standalone, c)
		}
	}
	if len(standalone) > 0 {
		for i := range standalone {
			container := standalone[i]
			if !m.matchesContainer(&container) {
				continue
			}
			rows = append(rows, selectorRow{kind: rowContainer, container: &container})
		}
	}

	m.rows = rows
	if len(m.rows) == 0 {
		m.cursor = 0
	} else if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	m.clampScroll()
}

func (m *selectorModel) visibleRows() int {
	rows := m.height - 4
	if m.filtering || m.filter != "" {
		rows--
	}
	if m.status != "" {
		rows--
	}
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m *selectorModel) clampScroll() {
	if m.cursor < 0 {
		m.cursor = 0
	}
	if len(m.rows) == 0 {
		m.scrollTop = 0
		return
	}
	if m.cursor >= len(m.rows) {
		m.cursor = len(m.rows) - 1
	}
	visible := m.visibleRows()
	if m.scrollTop > m.cursor {
		m.scrollTop = m.cursor
	}
	if m.cursor >= m.scrollTop+visible {
		m.scrollTop = m.cursor - visible + 1
	}
	maxTop := len(m.rows) - visible
	if maxTop < 0 {
		maxTop = 0
	}
	if m.scrollTop < 0 {
		m.scrollTop = 0
	}
	if m.scrollTop > maxTop {
		m.scrollTop = maxTop
	}
}

func (m selectorModel) focusedRow() *selectorRow {
	if len(m.rows) == 0 || m.cursor < 0 || m.cursor >= len(m.rows) {
		return nil
	}
	return &m.rows[m.cursor]
}

func (m selectorModel) focusedContainer() *Container {
	row := m.focusedRow()
	if row == nil || row.kind != rowContainer {
		return nil
	}
	return row.container
}

func (m selectorModel) focusedGroup() *ComposeGroup {
	row := m.focusedRow()
	if row == nil || row.kind != rowGroup {
		return nil
	}
	for i := range m.groups {
		if m.groups[i].Name == row.groupName {
			return &m.groups[i]
		}
	}
	return nil
}

func (m selectorModel) matchesGroup(name string) bool {
	if m.filter == "" {
		return true
	}
	return strings.Contains(strings.ToLower(name), strings.ToLower(m.filter))
}

func (m selectorModel) matchesContainer(c *Container) bool {
	if c == nil || m.filter == "" {
		return true
	}
	needle := strings.ToLower(m.filter)
	if strings.Contains(strings.ToLower(c.Name), needle) {
		return true
	}
	if strings.Contains(strings.ToLower(c.Image), needle) {
		return true
	}
	if strings.Contains(strings.ToLower(c.Project), needle) {
		return true
	}
	if strings.Contains(strings.ToLower(c.Status), needle) {
		return true
	}
	return strings.Contains(strings.ToLower(c.State), needle)
}

func (m selectorModel) chosenContainers() []Container {
	var chosen []Container
	for _, c := range m.containers {
		if m.selected[c.Name] {
			chosen = append(chosen, c)
		}
	}
	if len(chosen) > 0 {
		return chosen
	}

	row := m.focusedRow()
	if row == nil {
		return nil
	}
	if row.kind == rowContainer && row.container != nil {
		return []Container{*row.container}
	}
	if row.kind == rowGroup {
		for _, c := range m.containers {
			if c.Project == row.groupName {
				chosen = append(chosen, c)
			}
		}
	}
	return chosen
}

func (m *selectorModel) toggleFocusedSelection() {
	row := m.focusedRow()
	if row == nil {
		return
	}
	if row.kind == rowContainer && row.container != nil {
		name := row.container.Name
		m.selected[name] = !m.selected[name]
		return
	}

	containers := m.groupContainers(row.groupName)
	if len(containers) == 0 {
		return
	}
	allSelected := true
	for _, c := range containers {
		if !m.selected[c.Name] {
			allSelected = false
			break
		}
	}
	for _, c := range containers {
		m.selected[c.Name] = !allSelected
	}
}

func (m *selectorModel) toggleFocusedCollapse() {
	row := m.focusedRow()
	if row == nil || row.kind != rowGroup {
		return
	}
	m.collapsed[row.groupName] = !m.collapsed[row.groupName]
	m.rebuildRows()
	if m.collapsed[row.groupName] {
		m.status = "collapsed " + row.groupName
	} else {
		m.status = "expanded " + row.groupName
	}
	if err := m.saveCollapsedState(); err != nil {
		m.status += " (state not saved)"
	}
}

func (m selectorModel) groupContainers(groupName string) []Container {
	var containers []Container
	for _, c := range m.containers {
		if c.Project == groupName {
			containers = append(containers, c)
		}
	}
	return containers
}

func (m selectorModel) Update(msg tea.Msg) (selectorModel, tea.Cmd, selectorAction) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()

	case inventoryLoadedMsg:
		if msg.err != nil {
			m.status = "refresh failed: " + msg.err.Error()
			return m, nil, selectorAction{}
		}
		selected := m.selected
		m.containers = msg.containers
		m.groups = msg.groups
		m.usage = msg.usage
		m.selected = make(map[string]bool)
		for _, c := range m.containers {
			if selected[c.Name] {
				m.selected[c.Name] = true
			}
		}
		m.ensureGroupCollapseDefaults()
		m.rebuildRows()
		m.status = fmt.Sprintf("inventory refreshed: %d containers, %d projects", len(m.containers), len(m.groups))

	case containerActionDoneMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("%s %s failed: %v", msg.action, msg.name, msg.err)
			return m, nil, selectorAction{}
		}
		m.status = fmt.Sprintf("%s %s done", msg.action, msg.name)
		return m, loadInventoryCmd(), selectorAction{}

	case groupActionDoneMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("%s project %s failed: %v", msg.action, msg.name, msg.err)
			return m, nil, selectorAction{}
		}
		m.status = fmt.Sprintf("%s project %s done", msg.action, msg.name)
		return m, loadInventoryCmd(), selectorAction{}

	case containerRunningMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("state check failed for %s: %v", msg.container.Name, msg.err)
			return m, nil, selectorAction{}
		}
		if msg.running {
			for _, c := range m.containers {
				if c.Name == msg.container.Name {
					return m, nil, selectorAction{logs: []Container{c}}
				}
			}
			return m, nil, selectorAction{logs: []Container{msg.container}}
		}
		m.status = fmt.Sprintf("container %s is not running; use enter for static logs or start it first", msg.container.Name)
		return m, nil, selectorAction{}

	case shellOpenedMsg:
		if msg.err != nil {
			m.status = fmt.Sprintf("shell open failed for %s: %v", msg.container.Name, msg.err)
			return m, nil, selectorAction{}
		}
		m.status = fmt.Sprintf("opened %s shell for %s in a new window", msg.shell, msg.container.Name)
		return m, nil, selectorAction{}

	case tea.KeyMsg:
		if m.filtering {
			switch msg.Type {
			case tea.KeyEsc:
				m.filtering = false
				if m.filter == "" {
					m.status = "filter cleared"
				} else {
					m.status = "filter applied: " + m.filter
				}
				return m, nil, selectorAction{}
			case tea.KeyEnter:
				m.filtering = false
				m.status = "filter applied: " + m.filter
				return m, nil, selectorAction{}
			case tea.KeyBackspace:
				if len(m.filter) > 0 {
					m.filter = m.filter[:len(m.filter)-1]
					m.rebuildRows()
					m.status = m.filterStatus()
				}
				return m, nil, selectorAction{}
			case tea.KeySpace:
				m.filter += " "
				m.rebuildRows()
				m.status = m.filterStatus()
				return m, nil, selectorAction{}
			case tea.KeyRunes:
				m.filter += msg.String()
				m.rebuildRows()
				m.status = m.filterStatus()
				return m, nil, selectorAction{}
			}
		}
		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit, selectorAction{}
		case tea.KeyEsc:
			if m.filter != "" {
				m.filter = ""
				m.rebuildRows()
				m.status = "filter cleared"
				return m, nil, selectorAction{}
			}
			return m, tea.Quit, selectorAction{}
		case tea.KeyUp:
			if m.cursor > 0 {
				m.cursor--
			}
			m.clampScroll()
		case tea.KeyDown:
			if m.cursor < len(m.rows)-1 {
				m.cursor++
			}
			m.clampScroll()
		case tea.KeyPgUp:
			m.cursor -= m.visibleRows()
			m.clampScroll()
		case tea.KeyPgDown:
			m.cursor += m.visibleRows()
			m.clampScroll()
		case tea.KeyHome:
			m.cursor = 0
			m.clampScroll()
		case tea.KeyEnd:
			m.cursor = len(m.rows) - 1
			m.clampScroll()
		case tea.KeySpace:
			m.toggleFocusedSelection()
			m.status = m.selectionStatus()
		case tea.KeyEnter:
			chosen := m.chosenContainers()
			if len(chosen) > 0 {
				return m, nil, selectorAction{logs: chosen}
			}
		default:
			switch msg.String() {
			case "q":
				return m, tea.Quit, selectorAction{}
			case "/":
				m.filtering = true
				m.status = m.filterStatus()
			case "k":
				if m.cursor > 0 {
					m.cursor--
				}
				m.clampScroll()
			case "j":
				if m.cursor < len(m.rows)-1 {
					m.cursor++
				}
				m.clampScroll()
			case " ", "space", "x":
				m.toggleFocusedSelection()
				m.status = m.selectionStatus()
			case "a":
				all := len(m.containers) > 0
				for _, c := range m.containers {
					if !m.selected[c.Name] {
						all = false
						break
					}
				}
				for _, c := range m.containers {
					m.selected[c.Name] = !all
				}
				m.status = m.selectionStatus()
			case "ctrl+r", "R":
				m.status = "refreshing inventory..."
				return m, loadInventoryCmd(), selectorAction{}
			case "l":
				if c := m.focusedContainer(); c != nil {
					return m, containerRunningCmd(c.Name), selectorAction{}
				}
			case "i":
				if c := m.focusedContainer(); c != nil {
					copy := *c
					return m, nil, selectorAction{details: &copy}
				}
			case "e":
				if c := m.focusedContainer(); c != nil {
					if c.State != "running" {
						m.status = "container is not running: " + c.Name
						return m, nil, selectorAction{}
					}
					m.status = "opening shell in a new window for " + c.Name + "..."
					return m, openShellCmd(*c), selectorAction{}
				}
			case "s":
				if c := m.focusedContainer(); c != nil {
					m.status = "starting " + c.Name + "..."
					return m, startContainerCmd(c.Name), selectorAction{}
				}
				if g := m.focusedGroup(); g != nil {
					m.status = "starting project " + g.Name + "..."
					return m, startGroupCmd(g.Name), selectorAction{}
				}
			case "t":
				if c := m.focusedContainer(); c != nil {
					m.status = "stopping " + c.Name + "..."
					return m, stopContainerCmd(c.Name), selectorAction{}
				}
				if g := m.focusedGroup(); g != nil {
					m.status = "stopping project " + g.Name + "..."
					return m, stopGroupCmd(g.Name), selectorAction{}
				}
			case "r":
				if c := m.focusedContainer(); c != nil {
					m.status = "restarting " + c.Name + "..."
					return m, restartContainerCmd(c.Name), selectorAction{}
				}
				if g := m.focusedGroup(); g != nil {
					m.status = "restarting project " + g.Name + "..."
					return m, restartGroupCmd(g.Name), selectorAction{}
				}
			case "g":
				if g := m.focusedGroup(); g != nil {
					m.status = "starting project " + g.Name + "..."
					return m, startGroupCmd(g.Name), selectorAction{}
				}
			case "u":
				m.status = "opening utilities..."
				return m, nil, selectorAction{tools: true}
			case "z":
				m.toggleFocusedCollapse()
			}
		}
	}
	return m, nil, selectorAction{}
}

var (
	titleStyle        = lipgloss.NewStyle().Bold(true).Foreground(monokaiPurple)
	groupStyle        = lipgloss.NewStyle().Bold(true).Foreground(monokaiBlue)
	cursorStyle       = lipgloss.NewStyle().Foreground(monokaiYellow).Bold(true)
	dimStyle          = lipgloss.NewStyle().Foreground(monokaiComment)
	checkedFg         = lipgloss.NewStyle().Foreground(monokaiGreen)
	runningStateStyle = lipgloss.NewStyle().Foreground(monokaiGreen)
	stoppedStateStyle = lipgloss.NewStyle().Foreground(monokaiOrange)
	errorStateStyle   = lipgloss.NewStyle().Foreground(monokaiRed)
)

func (m selectorModel) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Docker mini manager") + "\n")
	b.WriteString(dimStyle.Render(m.helpLine()) + "\n\n")
	if m.filtering || m.filter != "" {
		prefix := "filter"
		if m.filtering {
			prefix = "filter*"
		}
		b.WriteString(dimStyle.Render(prefix+": "+m.filter) + "\n")
	}
	if summary := m.diskUsageSummary(); summary != "" {
		b.WriteString(dimStyle.Render(summary) + "\n")
	}

	if len(m.rows) == 0 {
		b.WriteString(dimStyle.Render("no containers found") + "\n")
	} else {
		start := m.scrollTop
		end := start + m.visibleRows()
		if end > len(m.rows) {
			end = len(m.rows)
		}
		for i := start; i < end; i++ {
			row := m.rows[i]
			cursor := "  "
			if i == m.cursor {
				cursor = "> "
			}

			var line string
			if row.kind == rowGroup {
				selected := groupSelectionMark(m.groupContainers(row.groupName), m.selected)
				collapseMark := "[-]"
				if m.collapsed[row.groupName] {
					collapseMark = "[+]"
				}
				label := fmt.Sprintf("%s  %d/%d running  %s rw", row.group.Name, row.group.Running, row.group.Total, row.group.WritableSizeText)
				line = fmt.Sprintf("%s%s %s %s", cursor, selected, collapseMark, groupStyle.Render(label))
			} else {
				check := "[ ]"
				if row.container != nil && m.selected[row.container.Name] {
					check = checkedFg.Render("[x]")
				}
				if row.container != nil {
					ports := ""
					if row.container.State == "running" && row.container.Ports != "" {
						ports = compactPortMapping(row.container.Ports)
						if ports != "" {
							ports = "  " + dimStyle.Render(ports)
						}
					}
					line = fmt.Sprintf(
						"%s  %s %s  %s  %s  %s  %s%s",
						cursor,
						check,
						row.container.Name,
						renderState(row.container.State),
						dimStyle.Render(shortID(row.container.ID)),
						dimStyle.Render(row.container.WritableSizeText+" rw"),
						dimStyle.Render(row.container.Status),
						ports,
					)
				}
			}

			if i == m.cursor {
				line = cursorStyle.Render(line)
			}
			b.WriteString(line + "\n")
		}
		if len(m.rows) > end {
			b.WriteString(dimStyle.Render(fmt.Sprintf("... %d more", len(m.rows)-end)) + "\n")
		}
	}

	if m.status != "" {
		b.WriteString("\n" + dimStyle.Render(m.status))
	}
	return b.String()
}

func (m selectorModel) helpLine() string {
	return "↑/↓ or j/k move · pgup/pgdn scroll · space/x select · enter logs · i inspect · e shell window · u utilities · s/t/r container or project · z collapse · / filter · ctrl+r refresh · q quit"
}

func (m selectorModel) diskUsageSummary() string {
	parts := make([]string, 0, 3)
	if m.usage.ContainersSizeText != "" {
		parts = append(parts, "containers "+m.usage.ContainersSizeText)
	}
	if m.usage.VolumesSizeText != "" {
		parts = append(parts, "volumes "+m.usage.VolumesSizeText)
	}
	if m.usage.BuildCacheSizeText != "" {
		parts = append(parts, "build cache "+m.usage.BuildCacheSizeText)
	}
	return strings.Join(parts, "  ·  ")
}

func (m selectorModel) selectionStatus() string {
	count := 0
	for _, c := range m.containers {
		if m.selected[c.Name] {
			count++
		}
	}
	if count == 0 {
		return "nothing selected"
	}
	return fmt.Sprintf("selected: %d", count)
}

func (m selectorModel) filterStatus() string {
	if m.filter == "" {
		return "filter: empty"
	}
	return "filter: " + m.filter
}

func renderState(state string) string {
	switch state {
	case "running":
		return runningStateStyle.Render(state)
	case "exited", "created", "paused", "dead":
		return stoppedStateStyle.Render(state)
	default:
		return errorStateStyle.Render(state)
	}
}

func compactPortMapping(ports string) string {
	parts := strings.Split(ports, ",")
	compact := make([]string, 0, len(parts))
	seen := make(map[string]bool, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" || !strings.Contains(part, "->") {
			continue
		}

		host, container, ok := strings.Cut(part, "->")
		if !ok {
			continue
		}
		hostPort := portLabel(host)
		containerPort := portLabel(container)
		if hostPort == "" || containerPort == "" {
			continue
		}

		label := hostPort + "->" + containerPort
		if seen[label] {
			continue
		}
		seen[label] = true
		compact = append(compact, label)
	}
	return strings.Join(compact, ", ")
}

func portLabel(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if idx := strings.Index(value, "/"); idx >= 0 {
		value = value[:idx]
	}
	if idx := strings.LastIndex(value, "]:"); idx >= 0 {
		return value[idx+2:]
	}
	if idx := strings.LastIndex(value, ":"); idx >= 0 {
		return value[idx+1:]
	}
	return value
}

func groupSelectionMark(containers []Container, selected map[string]bool) string {
	if len(containers) == 0 {
		return "[-]"
	}
	selectedCount := 0
	for _, c := range containers {
		if selected[c.Name] {
			selectedCount++
		}
	}
	switch {
	case selectedCount == 0:
		return "[ ]"
	case selectedCount == len(containers):
		return checkedFg.Render("[x]")
	default:
		return checkedFg.Render("[-]")
	}
}

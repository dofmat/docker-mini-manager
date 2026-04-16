package main

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type logLineMsg struct {
	name string
	line string
}

type logClosedMsg struct {
	name string
}

type reattachedMsg struct {
	name string
	ch   <-chan string
	stop func()
}

type reattachFailedMsg struct {
	name string
	err  error
}

type restartDoneMsg struct {
	name string
	err  error
}

type containerStateMsg struct {
	name    string
	running bool
	err     error
}

type paneStatus int

const (
	statusStreaming paneStatus = iota
	statusRestarting
	statusReattaching
	statusError
)

type pane struct {
	container   Container
	lines       []string
	ch          <-chan string
	stop        func()
	status      paneStatus
	statusText  string
	reattempts  int
	stateChecks int
}

func (p *pane) name() string { return p.container.Name }

type viewerModel struct {
	panes    []*pane
	focused  int
	width    int
	height   int
	maxLines int
}

func newViewer(cs []Container, w, h int) viewerModel {
	panes := make([]*pane, 0, len(cs))
	for _, c := range cs {
		p := &pane{container: c, status: statusStreaming}
		follow := c.State == "running"
		ch, stop, err := streamLogs(c.Name, follow)
		if err != nil {
			p.lines = []string{"error starting logs: " + err.Error()}
			p.status = statusError
			p.statusText = err.Error()
		} else if !follow {
			p.statusText = "container is not running"
		} else {
			p.ch = ch
			p.stop = stop
		}
		if !follow && ch != nil {
			p.ch = ch
			p.stop = stop
		}
		panes = append(panes, p)
	}
	return viewerModel{panes: panes, width: w, height: h, maxLines: 2000}
}

func waitLine(name string, ch <-chan string) tea.Cmd {
	return func() tea.Msg {
		line, ok := <-ch
		if !ok {
			return logClosedMsg{name: name}
		}
		return logLineMsg{name: name, line: line}
	}
}

func reattachCmd(name string, delay time.Duration) tea.Cmd {
	return func() tea.Msg {
		if delay > 0 {
			time.Sleep(delay)
		}
		ch, stop, err := streamLogs(name, true)
		if err != nil {
			return reattachFailedMsg{name: name, err: err}
		}
		return reattachedMsg{name: name, ch: ch, stop: stop}
	}
}

func containerStateCmd(name string, delay time.Duration) tea.Cmd {
	return func() tea.Msg {
		if delay > 0 {
			time.Sleep(delay)
		}
		running, err := isContainerRunning(name)
		return containerStateMsg{name: name, running: running, err: err}
	}
}

func restartCmd(name string) tea.Cmd {
	return func() tea.Msg {
		return restartDoneMsg{name: name, err: restartContainer(name)}
	}
}

func (m viewerModel) Init() tea.Cmd {
	var cmds []tea.Cmd
	for _, p := range m.panes {
		if p.ch != nil {
			cmds = append(cmds, waitLine(p.name(), p.ch))
		}
	}
	return tea.Batch(cmds...)
}

func (m viewerModel) stopAll() {
	for _, p := range m.panes {
		if p.stop != nil {
			p.stop()
		}
	}
}

func (m viewerModel) findPane(name string) *pane {
	for _, p := range m.panes {
		if p.container.Name == name {
			return p
		}
	}
	return nil
}

func (m *viewerModel) appendLine(p *pane, l string) {
	p.lines = append(p.lines, l)
	if len(p.lines) > m.maxLines {
		p.lines = p.lines[len(p.lines)-m.maxLines:]
	}
}

func (m viewerModel) gridDimensions() (int, int) {
	n := len(m.panes)
	if n == 0 {
		return 0, 0
	}
	cols := minInt(2, n)
	rows := (n + cols - 1) / cols
	return cols, rows
}

func (m viewerModel) Update(msg tea.Msg) (viewerModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case tea.KeyMsg:
		switch msg.String() {
		case "q", "ctrl+c":
			m.stopAll()
			return m, tea.Quit
		case "esc", "b":
			m.stopAll()
			return m, func() tea.Msg { return backToSelectorMsg{} }
		case "tab":
			if len(m.panes) > 0 {
				m.focused = (m.focused + 1) % len(m.panes)
			}
		case "shift+tab":
			if len(m.panes) > 0 {
				m.focused = (m.focused - 1 + len(m.panes)) % len(m.panes)
			}
		case "left", "h":
			if len(m.panes) > 0 {
				cols, _ := m.gridDimensions()
				if cols > 0 && m.focused%cols > 0 {
					m.focused--
				}
			}
		case "right", "l":
			if len(m.panes) > 0 {
				cols, _ := m.gridDimensions()
				if cols > 0 && m.focused+1 < len(m.panes) && m.focused%cols < cols-1 {
					m.focused++
				}
			}
		case "up", "k":
			if len(m.panes) > 0 {
				cols, _ := m.gridDimensions()
				if cols > 0 && m.focused-cols >= 0 {
					m.focused -= cols
				}
			}
		case "down", "j":
			if len(m.panes) > 0 {
				cols, _ := m.gridDimensions()
				if cols > 0 && m.focused+cols < len(m.panes) {
					m.focused += cols
				}
			}
		case "r":
			if m.focused >= 0 && m.focused < len(m.panes) {
				p := m.panes[m.focused]
				p.status = statusRestarting
				p.statusText = "restart requested"
				m.appendLine(p, dimMarker("--- restart requested ---"))
				return m, restartCmd(p.container.Name)
			}
		}

	case logLineMsg:
		if p := m.findPane(msg.name); p != nil {
			m.appendLine(p, msg.line)
			return m, waitLine(msg.name, p.ch)
		}

	case logClosedMsg:
		p := m.findPane(msg.name)
		if p == nil {
			return m, nil
		}
		p.ch = nil
		p.stateChecks = 0
		p.statusText = "stream closed"
		return m, containerStateCmd(msg.name, 0)

	case containerStateMsg:
		p := m.findPane(msg.name)
		if p == nil {
			return m, nil
		}
		if msg.err != nil {
			p.status = statusError
			p.statusText = "state check failed: " + msg.err.Error()
			m.appendLine(p, dimMarker("--- state check failed: "+msg.err.Error()+" ---"))
			return m, nil
		}
		if !msg.running {
			p.stateChecks++
			if p.stateChecks <= 20 {
				if p.stateChecks == 1 {
					m.appendLine(p, dimMarker("--- waiting for container to start ---"))
				}
				p.status = statusReattaching
				p.statusText = fmt.Sprintf("waiting for container to start... (%d)", p.stateChecks)
				return m, containerStateCmd(msg.name, 500*time.Millisecond)
			}
			p.status = statusError
			p.statusText = "container stopped"
			m.appendLine(p, dimMarker("--- container stopped ---"))
			return m, nil
		}
		p.stateChecks = 0
		p.status = statusReattaching
		p.statusText = "stream closed, reattaching..."
		m.appendLine(p, dimMarker("--- stream closed, reattaching ---"))
		return m, reattachCmd(msg.name, 500*time.Millisecond)

	case reattachedMsg:
		p := m.findPane(msg.name)
		if p == nil {
			msg.stop()
			return m, nil
		}
		if p.stop != nil {
			p.stop()
		}
		p.ch = msg.ch
		p.stop = msg.stop
		p.status = statusStreaming
		p.statusText = ""
		p.reattempts = 0
		p.stateChecks = 0
		m.appendLine(p, dimMarker("--- reattached ---"))
		return m, waitLine(msg.name, msg.ch)

	case reattachFailedMsg:
		p := m.findPane(msg.name)
		if p == nil {
			return m, nil
		}
		p.reattempts++
		delay := time.Duration(1) * time.Second
		if p.reattempts > 5 {
			delay = 3 * time.Second
		}
		p.statusText = fmt.Sprintf("reattach attempt %d failed: %v", p.reattempts, msg.err)
		return m, reattachCmd(msg.name, delay)

	case restartDoneMsg:
		p := m.findPane(msg.name)
		if p == nil {
			return m, nil
		}
		if msg.err != nil {
			p.status = statusError
			p.statusText = "restart failed: " + msg.err.Error()
			m.appendLine(p, dimMarker("--- restart failed: "+msg.err.Error()+" ---"))
			return m, nil
		}
		p.statusText = "restart done"
		m.appendLine(p, dimMarker("--- restart done ---"))
		if p.status == statusRestarting {
			p.status = statusStreaming
		}
		return m, nil
	}
	return m, nil
}

var (
	paneBorderStyle = lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(monokaiPanel).
			Foreground(monokaiFg)
	paneFocusedBorderStyle = lipgloss.NewStyle().
				Border(lipgloss.RoundedBorder()).
				BorderForeground(monokaiPurple).
				Foreground(monokaiFg)
	paneTitleStyle = lipgloss.NewStyle().
			Bold(true).
			Foreground(monokaiYellow)
	paneStatusStyle = lipgloss.NewStyle().
			Foreground(monokaiOrange).
			Italic(true)
	dimLineStyle = lipgloss.NewStyle().
			Foreground(monokaiComment).
			Italic(true)
	helpStyle = lipgloss.NewStyle().
			Foreground(monokaiComment)
)

func dimMarker(s string) string { return dimLineStyle.Render(s) }

func (m viewerModel) View() string {
	if len(m.panes) == 0 || m.height <= 0 || m.width <= 0 {
		return ""
	}
	helpH := 1
	paneArea := m.height - helpH
	if paneArea < 3 {
		paneArea = 3
	}
	cols, rows := m.gridDimensions()
	if cols == 0 || rows == 0 {
		return ""
	}
	rowHeights := splitDimension(paneArea, rows, 3)
	sections := make([]string, 0, rows+1)
	for row := 0; row < rows; row++ {
		rowStart := row * cols
		rowCount := minInt(cols, len(m.panes)-rowStart)
		colWidths := splitDimension(m.width, rowCount, 1)
		cells := make([]string, 0, rowCount)
		for col := 0; col < cols; col++ {
			idx := rowStart + col
			if idx >= len(m.panes) {
				break
			}
			cells = append(cells, renderPane(m.panes[idx], colWidths[col], rowHeights[row], idx == m.focused))
		}
		if len(cells) > 0 {
			sections = append(sections, lipgloss.JoinHorizontal(lipgloss.Top, cells...))
		}
	}
	sections = append(sections, helpStyle.Render(m.helpLine()))
	return lipgloss.JoinVertical(lipgloss.Left, sections...)
}

func (m viewerModel) helpLine() string {
	return "tab cycle · arrows/hjkl move tile focus · r restart focused · b back · q quit"
}

func renderPane(p *pane, w, h int, focused bool) string {
	innerW := w - 2
	innerH := h - 2
	if innerW < 1 {
		innerW = 1
	}
	if innerH < 1 {
		innerH = 1
	}

	marker := "  "
	if focused {
		marker = "▶ "
	}
	title := marker + p.container.Name + "  " + shortID(p.container.ID)
	titleRendered := paneTitleStyle.Render(title)
	if p.statusText != "" {
		titleRendered += "  " + paneStatusStyle.Render("["+p.statusText+"]")
	}

	bodyH := innerH - 1
	if bodyH < 0 {
		bodyH = 0
	}

	visible := p.lines
	if len(visible) > bodyH {
		visible = visible[len(visible)-bodyH:]
	}

	rows := make([]string, 0, innerH)
	rows = append(rows, truncate(titleRendered, innerW))
	for _, l := range visible {
		rows = append(rows, truncate(l, innerW))
	}
	for len(rows) < innerH {
		rows = append(rows, "")
	}

	content := strings.Join(rows, "\n")
	style := paneBorderStyle
	if focused {
		style = paneFocusedBorderStyle
	}
	return style.Width(innerW).Height(innerH).Render(content)
}

func shortID(id string) string {
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

func truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	if len(s) > w {
		return s[:w]
	}
	return s
}

func splitDimension(total, parts, minSize int) []int {
	if parts <= 0 {
		return nil
	}
	dims := make([]int, parts)
	base := total / parts
	extra := total % parts
	for i := range dims {
		dims[i] = base
		if i < extra {
			dims[i]++
		}
		if dims[i] < minSize {
			dims[i] = minSize
		}
	}
	return dims
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

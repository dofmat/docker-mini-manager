package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type detailsLoadedMsg struct {
	container Container
	body      string
	err       error
}

type backToSelectorMsg struct{}

type detailsModel struct {
	container Container
	lines     []string
	scrollTop int
	width     int
	height    int
	loading   bool
	err       string
}

func newDetails(c Container, w, h int) detailsModel {
	return detailsModel{container: c, width: w, height: h, loading: true}
}

func loadDetailsCmd(c Container) tea.Cmd {
	return func() tea.Msg {
		body, err := inspectContainer(c.Name)
		return detailsLoadedMsg{container: c, body: body, err: err}
	}
}

func (m detailsModel) Init() tea.Cmd {
	return loadDetailsCmd(m.container)
}

func (m *detailsModel) visibleRows() int {
	rows := m.height - 4
	if rows < 1 {
		rows = 1
	}
	return rows
}

func (m *detailsModel) clampScroll() {
	if m.scrollTop < 0 {
		m.scrollTop = 0
	}
	maxTop := len(m.lines) - m.visibleRows()
	if maxTop < 0 {
		maxTop = 0
	}
	if m.scrollTop > maxTop {
		m.scrollTop = maxTop
	}
}

func (m detailsModel) Update(msg tea.Msg) (detailsModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampScroll()

	case detailsLoadedMsg:
		if msg.container.Name != m.container.Name {
			return m, nil
		}
		m.loading = false
		if msg.err != nil {
			m.err = msg.err.Error()
			m.lines = []string{"failed to load inspect: " + msg.err.Error()}
			return m, nil
		}
		m.lines = strings.Split(msg.body, "\n")
		m.clampScroll()

	case tea.KeyMsg:
		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit
		case tea.KeyEsc:
			return m, func() tea.Msg { return backToSelectorMsg{} }
		case tea.KeyUp:
			m.scrollTop--
			m.clampScroll()
		case tea.KeyDown:
			m.scrollTop++
			m.clampScroll()
		case tea.KeyPgUp:
			m.scrollTop -= m.visibleRows()
			m.clampScroll()
		case tea.KeyPgDown:
			m.scrollTop += m.visibleRows()
			m.clampScroll()
		case tea.KeyHome:
			m.scrollTop = 0
		case tea.KeyEnd:
			m.scrollTop = len(m.lines)
			m.clampScroll()
		default:
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "b", "i":
				return m, func() tea.Msg { return backToSelectorMsg{} }
			case "k":
				m.scrollTop--
				m.clampScroll()
			case "j":
				m.scrollTop++
				m.clampScroll()
			}
		}
	}
	return m, nil
}

var detailsHelpStyle = lipgloss.NewStyle().Foreground(monokaiComment)

func (m detailsModel) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Container Inspect") + "\n")
	meta := m.container.Name + "  " + shortID(m.container.ID) + "  " + m.container.Image
	if m.container.WritableSizeText != "" {
		meta += "  " + m.container.WritableSizeText + " rw"
	}
	if m.container.VirtualSizeText != "" {
		meta += "  " + m.container.VirtualSizeText + " virtual"
	}
	b.WriteString(dimStyle.Render(meta) + "\n")
	b.WriteString(detailsHelpStyle.Render("↑/↓ or j/k scroll · pgup/pgdn jump · b/esc back · q quit") + "\n\n")

	if m.loading {
		b.WriteString(dimStyle.Render("loading inspect..."))
		return b.String()
	}

	start := m.scrollTop
	end := start + m.visibleRows()
	if end > len(m.lines) {
		end = len(m.lines)
	}
	for i := start; i < end; i++ {
		b.WriteString(truncate(m.lines[i], max(1, m.width)) + "\n")
	}
	if len(m.lines) > end {
		b.WriteString(detailsHelpStyle.Render("... more"))
	}
	return b.String()
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}

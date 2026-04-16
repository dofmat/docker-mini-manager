package main

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type utilityDoneMsg struct {
	name   string
	output string
	err    error
}

type utilityItem struct {
	name        string
	title       string
	description string
	confirmText string
	run         func() (string, error)
}

type utilitiesModel struct {
	items      []utilityItem
	cursor     int
	width      int
	height     int
	status     string
	confirming bool
	running    bool
}

func newUtilities(w, h int) utilitiesModel {
	return utilitiesModel{
		width:  w,
		height: h,
		items: []utilityItem{
			{
				name:        "build-cache-prune",
				title:       "Prune Build Cache",
				description: "Remove unused Docker build cache",
				confirmText: "Delete unused build cache?",
				run:         pruneBuildCache,
			},
		},
		status: "select a utility",
	}
}

func runUtilityCmd(item utilityItem) tea.Cmd {
	return func() tea.Msg {
		out, err := item.run()
		return utilityDoneMsg{name: item.name, output: out, err: err}
	}
}

func (m utilitiesModel) focusedItem() *utilityItem {
	if len(m.items) == 0 || m.cursor < 0 || m.cursor >= len(m.items) {
		return nil
	}
	return &m.items[m.cursor]
}

func (m utilitiesModel) Init() tea.Cmd { return nil }

func (m utilitiesModel) Update(msg tea.Msg) (utilitiesModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height

	case utilityDoneMsg:
		m.running = false
		m.confirming = false
		if msg.err != nil {
			m.status = msg.err.Error()
			return m, nil
		}
		m.status = summarizeUtilityOutput(msg.output)

	case tea.KeyMsg:
		if m.running {
			switch msg.Type {
			case tea.KeyEsc:
				return m, func() tea.Msg { return backToSelectorMsg{} }
			}
			return m, nil
		}

		if m.confirming {
			switch msg.Type {
			case tea.KeyEsc:
				m.confirming = false
				m.status = "cancelled"
				return m, nil
			}
			switch msg.String() {
			case "y", "Y":
				if item := m.focusedItem(); item != nil {
					m.running = true
					m.status = "running " + item.title + "..."
					return m, runUtilityCmd(*item)
				}
			case "n", "N", "b":
				m.confirming = false
				m.status = "cancelled"
				return m, nil
			}
			return m, nil
		}

		switch msg.Type {
		case tea.KeyCtrlC:
			return m, tea.Quit
		case tea.KeyEsc:
			return m, func() tea.Msg { return backToSelectorMsg{} }
		case tea.KeyUp:
			if m.cursor > 0 {
				m.cursor--
			}
		case tea.KeyDown:
			if m.cursor < len(m.items)-1 {
				m.cursor++
			}
		case tea.KeyEnter:
			if item := m.focusedItem(); item != nil {
				m.confirming = true
				m.status = item.confirmText + " [y/n]"
			}
		default:
			switch msg.String() {
			case "q":
				return m, tea.Quit
			case "b", "u":
				return m, func() tea.Msg { return backToSelectorMsg{} }
			case "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "j":
				if m.cursor < len(m.items)-1 {
					m.cursor++
				}
			}
		}
	}

	return m, nil
}

var utilityDangerStyle = lipgloss.NewStyle().Foreground(monokaiOrange)

func (m utilitiesModel) View() string {
	var b strings.Builder
	b.WriteString(titleStyle.Render("Utilities") + "\n")
	b.WriteString(dimStyle.Render("↑/↓ or j/k move · enter run · y/n confirm · b/esc back · q quit") + "\n\n")

	for i, item := range m.items {
		cursor := "  "
		if i == m.cursor {
			cursor = "> "
		}
		line := cursor + item.title + "  " + dimStyle.Render(item.description)
		if i == m.cursor {
			line = cursorStyle.Render(line)
		}
		b.WriteString(line + "\n")
	}

	b.WriteString("\n")
	if m.confirming {
		b.WriteString(utilityDangerStyle.Render("confirm: "+m.status) + "\n")
	} else if m.status != "" {
		b.WriteString(dimStyle.Render("status: "+m.status) + "\n")
	}
	return b.String()
}

func summarizeUtilityOutput(out string) string {
	out = strings.TrimSpace(out)
	if out == "" {
		return "done"
	}
	lines := strings.Split(out, "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "Total reclaimed space:") {
			return strings.ToLower(line)
		}
	}
	return lines[len(lines)-1]
}

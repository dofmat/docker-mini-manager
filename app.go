package main

import (
	tea "github.com/charmbracelet/bubbletea"
)

type appState int

const (
	stateSelect appState = iota
	stateView
	stateDetails
	stateUtilities
)

type appModel struct {
	state     appState
	selector  selectorModel
	viewer    viewerModel
	details   detailsModel
	utilities utilitiesModel
	lastTitle string
	width     int
	height    int
}

func newApp(cs []Container) appModel {
	return appModel{
		state:    stateSelect,
		selector: newSelector(cs),
	}
}

func (m appModel) Init() tea.Cmd { return m.syncTitleCmd() }

func (m appModel) desiredTitle() string {
	switch m.state {
	case stateSelect:
		if c := m.selector.focusedContainer(); c != nil {
			return "Docker Mini Manager | " + c.Name + " | " + c.State
		}
		if g := m.selector.focusedGroup(); g != nil {
			return "Docker Mini Manager | project " + g.Name
		}
		return "Docker Mini Manager | selector"
	case stateView:
		if len(m.viewer.panes) == 1 {
			return "Docker Mini Manager | logs | " + m.viewer.panes[0].container.Name
		}
		if m.viewer.focused >= 0 && m.viewer.focused < len(m.viewer.panes) {
			return "Docker Mini Manager | logs | " + m.viewer.panes[m.viewer.focused].container.Name
		}
		return "Docker Mini Manager | logs"
	case stateDetails:
		return "Docker Mini Manager | inspect | " + m.details.container.Name
	case stateUtilities:
		return "Docker Mini Manager | utilities"
	default:
		return "Docker Mini Manager"
	}
}

func (m *appModel) syncTitleCmd() tea.Cmd {
	title := m.desiredTitle()
	if title == m.lastTitle {
		return nil
	}
	m.lastTitle = title
	return setWindowTitleCmd(title)
}

func (m appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	finish := func(cmd tea.Cmd) (tea.Model, tea.Cmd) {
		return m, tea.Batch(cmd, m.syncTitleCmd())
	}

	if ws, ok := msg.(tea.WindowSizeMsg); ok {
		m.width, m.height = ws.Width, ws.Height
	}

	switch m.state {
	case stateSelect:
		var cmd tea.Cmd
		var action selectorAction
		m.selector, cmd, action = m.selector.Update(msg)
		if action.logs != nil {
			m.state = stateView
			m.viewer = newViewer(action.logs, m.width, m.height)
			return finish(m.viewer.Init())
		}
		if action.details != nil {
			m.state = stateDetails
			m.details = newDetails(*action.details, m.width, m.height)
			return finish(m.details.Init())
		}
		if action.tools {
			m.state = stateUtilities
			m.utilities = newUtilities(m.width, m.height)
			return finish(m.utilities.Init())
		}
		return finish(cmd)
	case stateView:
		if _, ok := msg.(backToSelectorMsg); ok {
			m.state = stateSelect
			return finish(loadInventoryCmd())
		}
		var cmd tea.Cmd
		m.viewer, cmd = m.viewer.Update(msg)
		return finish(cmd)
	case stateDetails:
		if _, ok := msg.(backToSelectorMsg); ok {
			m.state = stateSelect
			return finish(loadInventoryCmd())
		}
		var cmd tea.Cmd
		m.details, cmd = m.details.Update(msg)
		return finish(cmd)
	case stateUtilities:
		if _, ok := msg.(backToSelectorMsg); ok {
			m.state = stateSelect
			return finish(loadInventoryCmd())
		}
		var cmd tea.Cmd
		m.utilities, cmd = m.utilities.Update(msg)
		return finish(cmd)
	}
	return finish(nil)
}

func (m appModel) View() string {
	switch m.state {
	case stateSelect:
		return m.selector.View()
	case stateView:
		return m.viewer.View()
	case stateDetails:
		return m.details.View()
	case stateUtilities:
		return m.utilities.View()
	}
	return ""
}

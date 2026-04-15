package main

import (
	tea "github.com/charmbracelet/bubbletea"
)

type appState int

const (
	stateSelect appState = iota
	stateView
	stateDetails
)

type appModel struct {
	state    appState
	selector selectorModel
	viewer   viewerModel
	details  detailsModel
	width    int
	height   int
}

func newApp(cs []Container) appModel {
	return appModel{
		state:    stateSelect,
		selector: newSelector(cs),
	}
}

func (m appModel) Init() tea.Cmd { return nil }

func (m appModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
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
			return m, m.viewer.Init()
		}
		if action.details != nil {
			m.state = stateDetails
			m.details = newDetails(*action.details, m.width, m.height)
			return m, m.details.Init()
		}
		return m, cmd
	case stateView:
		if _, ok := msg.(backToSelectorMsg); ok {
			m.state = stateSelect
			return m, loadInventoryCmd()
		}
		var cmd tea.Cmd
		m.viewer, cmd = m.viewer.Update(msg)
		return m, cmd
	case stateDetails:
		if _, ok := msg.(backToSelectorMsg); ok {
			m.state = stateSelect
			return m, loadInventoryCmd()
		}
		var cmd tea.Cmd
		m.details, cmd = m.details.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m appModel) View() string {
	switch m.state {
	case stateSelect:
		return m.selector.View()
	case stateView:
		return m.viewer.View()
	case stateDetails:
		return m.details.View()
	}
	return ""
}

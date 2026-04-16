package main

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

func sanitizeTitle(title string) string {
	title = strings.ReplaceAll(title, "\x1b", "")
	title = strings.ReplaceAll(title, "\a", "")
	title = strings.ReplaceAll(title, "\n", " ")
	title = strings.ReplaceAll(title, "\r", " ")
	return strings.TrimSpace(title)
}

func setWindowTitleCmd(title string) tea.Cmd {
	title = sanitizeTitle(title)
	return func() tea.Msg {
		fmt.Printf("\x1b]0;%s\a", title)
		return nil
	}
}

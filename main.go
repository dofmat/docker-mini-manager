package main

import (
	"fmt"
	"os"

	tea "github.com/charmbracelet/bubbletea"
)

func main() {
	if err := ensureDockerReady(); err != nil {
		fmt.Fprintf(os.Stderr, "failed to start docker: %v\n", err)
		os.Exit(1)
	}

	containers, err := listContainers()
	if err != nil {
		fmt.Fprintf(os.Stderr, "failed to list containers: %v\n", err)
		os.Exit(1)
	}
	if len(containers) == 0 {
		fmt.Println("no containers found")
		return
	}

	p := tea.NewProgram(newApp(containers), tea.WithAltScreen(), tea.WithInputTTY())
	if _, err := p.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

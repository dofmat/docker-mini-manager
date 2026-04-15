package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"sort"
	"strings"
	"sync"
)

type Container struct {
	ID      string
	Name    string
	Image   string
	State   string
	Status  string
	Project string
}

type ComposeGroup struct {
	Name       string
	Containers []Container
	Running    int
	Total      int
}

func listContainers() ([]Container, error) {
	cmd := exec.Command(
		"docker",
		"ps",
		"-a",
		"--format",
		"{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}\t{{.Label \"com.docker.compose.project\"}}",
	)
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	var cs []Container
	for _, line := range strings.Split(strings.TrimRight(string(out), "\n"), "\n") {
		if line == "" {
			continue
		}
		parts := strings.SplitN(line, "\t", 6)
		if len(parts) < 6 {
			continue
		}
		cs = append(cs, Container{
			ID:      parts[0],
			Name:    parts[1],
			Image:   parts[2],
			State:   parts[3],
			Status:  parts[4],
			Project: parts[5],
		})
	}
	sort.Slice(cs, func(i, j int) bool { return cs[i].Name < cs[j].Name })
	return cs, nil
}

func listComposeGroups(cs []Container) []ComposeGroup {
	groupsByName := make(map[string]*ComposeGroup)
	for _, c := range cs {
		if c.Project == "" {
			continue
		}
		g := groupsByName[c.Project]
		if g == nil {
			g = &ComposeGroup{Name: c.Project}
			groupsByName[c.Project] = g
		}
		g.Containers = append(g.Containers, c)
		g.Total++
		if c.State == "running" {
			g.Running++
		}
	}

	groups := make([]ComposeGroup, 0, len(groupsByName))
	for _, g := range groupsByName {
		sort.Slice(g.Containers, func(i, j int) bool { return g.Containers[i].Name < g.Containers[j].Name })
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups
}

func startContainer(name string) error {
	cmd := exec.Command("docker", "start", name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func stopContainer(name string) error {
	cmd := exec.Command("docker", "stop", name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func restartContainer(name string) error {
	cmd := exec.Command("docker", "restart", name)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func startComposeGroup(name string) error {
	containers, err := listContainers()
	if err != nil {
		return err
	}

	args := []string{"start"}
	for _, c := range containers {
		if c.Project != name || c.State == "running" {
			continue
		}
		args = append(args, c.Name)
	}
	if len(args) == 1 {
		return nil
	}

	cmd := exec.Command("docker", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func stopComposeGroup(name string) error {
	containers, err := listContainers()
	if err != nil {
		return err
	}

	args := []string{"stop"}
	for _, c := range containers {
		if c.Project != name || c.State != "running" {
			continue
		}
		args = append(args, c.Name)
	}
	if len(args) == 1 {
		return nil
	}

	cmd := exec.Command("docker", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func restartComposeGroup(name string) error {
	containers, err := listContainers()
	if err != nil {
		return err
	}

	args := []string{"restart"}
	for _, c := range containers {
		if c.Project != name {
			continue
		}
		args = append(args, c.Name)
	}
	if len(args) == 1 {
		return nil
	}

	cmd := exec.Command("docker", args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}
	return nil
}

func isContainerRunning(ref string) (bool, error) {
	cmd := exec.Command("docker", "inspect", "-f", "{{.State.Running}}", ref)
	out, err := cmd.Output()
	if err != nil {
		return false, err
	}
	return strings.TrimSpace(string(out)) == "true", nil
}

func inspectContainer(ref string) (string, error) {
	cmd := exec.Command("docker", "inspect", ref)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s: %w", strings.TrimSpace(string(out)), err)
	}

	var decoded any
	if err := json.Unmarshal(out, &decoded); err != nil {
		return string(out), nil
	}

	pretty, err := json.MarshalIndent(decoded, "", "  ")
	if err != nil {
		return string(out), nil
	}
	return string(pretty), nil
}

type execShell struct {
	Name string
	Args []string
}

func detectContainerShell(ref string) (execShell, error) {
	candidates := []execShell{
		{Name: "/bin/sh", Args: []string{"-c", "exit"}},
		{Name: "/bin/bash", Args: []string{"-c", "exit"}},
		{Name: "/busybox/sh", Args: []string{"-c", "exit"}},
		{Name: "sh", Args: []string{"-c", "exit"}},
		{Name: "bash", Args: []string{"-c", "exit"}},
		{Name: "cmd.exe", Args: []string{"/c", "exit"}},
		{Name: "powershell.exe", Args: []string{"-Command", "exit"}},
	}

	for _, candidate := range candidates {
		args := []string{"exec", ref, candidate.Name}
		args = append(args, candidate.Args...)
		cmd := exec.Command("docker", args...)
		if err := cmd.Run(); err == nil {
			return candidate, nil
		}
	}

	return execShell{}, fmt.Errorf("no supported shell found in container")
}

func execContainerShellProcess(ref string) (*exec.Cmd, string, error) {
	shell, err := detectContainerShell(ref)
	if err != nil {
		return nil, "", err
	}
	args := []string{"exec", "-it", ref, shell.Name}
	cmd := exec.Command("docker", args...)
	return cmd, shell.Name, nil
}

func streamLogs(ref string, follow bool) (<-chan string, func(), error) {
	args := []string{"logs"}
	if follow {
		args = append(args, "-f")
	}
	args = append(args, "--tail", "200", ref)
	cmd := exec.Command("docker", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}

	ch := make(chan string, 256)
	var wg sync.WaitGroup
	read := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			ch <- sc.Text()
		}
	}
	wg.Add(2)
	go read(stdout)
	go read(stderr)
	go func() {
		wg.Wait()
		_ = cmd.Wait()
		close(ch)
	}()

	stop := func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	return ch, stop, nil
}

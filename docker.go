package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Container struct {
	ID                string
	Name              string
	Image             string
	State             string
	Status            string
	Ports             string
	Project           string
	WritableSizeBytes int64
	WritableSizeText  string
	VirtualSizeBytes  int64
	VirtualSizeText   string
}

type ComposeGroup struct {
	Name              string
	Containers        []Container
	Running           int
	Total             int
	WritableSizeBytes int64
	WritableSizeText  string
}

type dockerDiskUsage struct {
	ContainersSizeText string
	VolumesSizeText    string
	BuildCacheSizeText string
}

func ensureDockerReady() error {
	if err := dockerInfo(); err == nil {
		return nil
	}

	if err := startDockerDesktop(); err != nil {
		return err
	}

	deadline := time.Now().Add(90 * time.Second)
	var lastErr error
	for time.Now().Before(deadline) {
		if err := dockerInfo(); err == nil {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(2 * time.Second)
	}

	if lastErr == nil {
		lastErr = fmt.Errorf("docker is still unavailable")
	}
	return fmt.Errorf("docker did not become ready after startup: %w", lastErr)
}

func dockerInfo() error {
	cmd := exec.Command("docker", "info", "--format", "{{.ServerVersion}}")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			return err
		}
		return fmt.Errorf("%s", msg)
	}
	return nil
}

func startDockerDesktop() error {
	for _, path := range dockerDesktopCandidates() {
		if _, err := os.Stat(path); err != nil {
			continue
		}

		cmd := exec.Command(path)
		if err := cmd.Start(); err != nil {
			return fmt.Errorf("failed to start Docker Desktop: %w", err)
		}
		_ = cmd.Process.Release()
		return nil
	}

	return fmt.Errorf("docker daemon is unavailable and Docker Desktop was not found")
}

func dockerDesktopCandidates() []string {
	paths := []string{
		filepath.Join(os.Getenv("ProgramFiles"), "Docker", "Docker", "Docker Desktop.exe"),
		filepath.Join(os.Getenv("ProgramW6432"), "Docker", "Docker", "Docker Desktop.exe"),
	}
	if localAppData := os.Getenv("LocalAppData"); localAppData != "" {
		paths = append(paths, filepath.Join(localAppData, "Docker", "Docker Desktop.exe"))
	}

	seen := make(map[string]bool, len(paths))
	uniq := make([]string, 0, len(paths))
	for _, path := range paths {
		if path == "" || seen[path] {
			continue
		}
		seen[path] = true
		uniq = append(uniq, path)
	}
	return uniq
}

func listContainers() ([]Container, error) {
	cmd := exec.Command(
		"docker",
		"ps",
		"-a",
		"--size",
		"--format",
		"{{.ID}}\t{{.Names}}\t{{.Image}}\t{{.State}}\t{{.Status}}\t{{.Ports}}\t{{.Label \"com.docker.compose.project\"}}\t{{.Size}}",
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
		parts := strings.SplitN(line, "\t", 8)
		if len(parts) < 8 {
			continue
		}
		writableBytes, writableText, virtualBytes, virtualText := parseContainerSize(parts[7])
		cs = append(cs, Container{
			ID:                parts[0],
			Name:              parts[1],
			Image:             parts[2],
			State:             parts[3],
			Status:            parts[4],
			Ports:             parts[5],
			Project:           parts[6],
			WritableSizeBytes: writableBytes,
			WritableSizeText:  writableText,
			VirtualSizeBytes:  virtualBytes,
			VirtualSizeText:   virtualText,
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
		g.WritableSizeBytes += c.WritableSizeBytes
		if c.State == "running" {
			g.Running++
		}
	}

	groups := make([]ComposeGroup, 0, len(groupsByName))
	for _, g := range groupsByName {
		g.WritableSizeText = humanizeBytes(g.WritableSizeBytes)
		sort.Slice(g.Containers, func(i, j int) bool { return g.Containers[i].Name < g.Containers[j].Name })
		groups = append(groups, *g)
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups
}

func dockerSystemUsage() (dockerDiskUsage, error) {
	cmd := exec.Command("docker", "system", "df", "--format", "{{json .}}")
	out, err := cmd.Output()
	if err != nil {
		return dockerDiskUsage{}, err
	}

	type row struct {
		Type string
		Size string
	}

	usage := dockerDiskUsage{}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		var decoded row
		if err := json.Unmarshal([]byte(line), &decoded); err != nil {
			continue
		}
		switch decoded.Type {
		case "Containers":
			usage.ContainersSizeText = decoded.Size
		case "Local Volumes":
			usage.VolumesSizeText = decoded.Size
		case "Build Cache":
			usage.BuildCacheSizeText = decoded.Size
		}
	}
	return usage, nil
}

func pruneBuildCache() (string, error) {
	cmd := exec.Command("docker", "builder", "prune", "-f")
	out, err := cmd.CombinedOutput()
	trimmed := strings.TrimSpace(string(out))
	if err != nil {
		if trimmed == "" {
			return "", err
		}
		return "", fmt.Errorf("%s: %w", trimmed, err)
	}
	return trimmed, nil
}

func parseContainerSize(raw string) (int64, string, int64, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, "0B", 0, ""
	}

	parts := strings.SplitN(raw, " (virtual ", 2)
	writableText := strings.TrimSpace(parts[0])
	writableBytes := parseHumanSize(writableText)

	var virtualText string
	var virtualBytes int64
	if len(parts) == 2 {
		virtualText = strings.TrimSuffix(strings.TrimSpace(parts[1]), ")")
		virtualBytes = parseHumanSize(virtualText)
	}

	if writableText == "" {
		writableText = humanizeBytes(writableBytes)
	}
	return writableBytes, writableText, virtualBytes, virtualText
}

func parseHumanSize(raw string) int64 {
	raw = strings.TrimSpace(strings.ReplaceAll(raw, ",", "."))
	if raw == "" {
		return 0
	}

	units := []struct {
		suffix string
		mul    float64
	}{
		{suffix: "TB", mul: 1024 * 1024 * 1024 * 1024},
		{suffix: "GB", mul: 1024 * 1024 * 1024},
		{suffix: "MB", mul: 1024 * 1024},
		{suffix: "kB", mul: 1024},
		{suffix: "KB", mul: 1024},
		{suffix: "B", mul: 1},
	}

	for _, unit := range units {
		if !strings.HasSuffix(raw, unit.suffix) {
			continue
		}
		value := strings.TrimSpace(strings.TrimSuffix(raw, unit.suffix))
		parsed, err := strconv.ParseFloat(value, 64)
		if err != nil {
			return 0
		}
		return int64(math.Round(parsed * unit.mul))
	}

	parsed, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0
	}
	return int64(math.Round(parsed))
}

func humanizeBytes(n int64) string {
	if n <= 0 {
		return "0B"
	}
	units := []string{"B", "KB", "MB", "GB", "TB"}
	value := float64(n)
	idx := 0
	for value >= 1024 && idx < len(units)-1 {
		value /= 1024
		idx++
	}
	if value >= 10 || idx == 0 {
		return fmt.Sprintf("%.0f%s", value, units[idx])
	}
	return fmt.Sprintf("%.1f%s", value, units[idx])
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

func openExternalShell(ref string) (string, error) {
	shell, err := detectContainerShell(ref)
	if err != nil {
		return "", err
	}

	title := sanitizeTitle("Docker Mini Manager | shell | " + ref + " | " + shell.Name)
	args := []string{"exec", "-it", ref, shell.Name}
	args = append(args, shellSessionArgs(shell)...)

	if err := launchExternalCommandWindow(title, "docker", args...); err != nil {
		return "", err
	}
	return shell.Name, nil
}

func launchExternalCommandWindow(title, name string, args ...string) error {
	title = sanitizeTitle(title)
	switch runtime.GOOS {
	case "windows":
		if runningInWindowsTerminal() {
			wtArgs := []string{"-w", "0", "new-tab", "--title", title, name}
			wtArgs = append(wtArgs, args...)
			cmd := exec.Command("wt.exe", wtArgs...)
			if err := cmd.Start(); err == nil {
				return nil
			}
		}
		cmdArgs := []string{"/d", "/c", "start", title, name}
		cmdArgs = append(cmdArgs, args...)
		cmd := exec.Command("cmd.exe", cmdArgs...)
		return cmd.Start()
	default:
		cmd := exec.Command(name, args...)
		return cmd.Start()
	}
}

func runningInWindowsTerminal() bool {
	if runtime.GOOS != "windows" {
		return false
	}
	if os.Getenv("WT_SESSION") == "" {
		return false
	}
	_, err := exec.LookPath("wt.exe")
	return err == nil
}

func shellSessionArgs(shell execShell) []string {
	switch shell.Name {
	case "/bin/sh", "/bin/bash", "/busybox/sh", "sh", "bash":
		return []string{"-i"}
	case "powershell.exe":
		return []string{"-NoLogo", "-NoExit"}
	default:
		return nil
	}
}

func startExecShellSession(ref string) (<-chan string, io.WriteCloser, func(), string, error) {
	shell, err := detectContainerShell(ref)
	if err != nil {
		return nil, nil, nil, "", err
	}

	args := []string{"exec", "-i", ref, shell.Name}
	args = append(args, shellSessionArgs(shell)...)
	cmd := exec.Command("docker", args...)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, nil, "", err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, nil, "", err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, nil, nil, "", err
	}
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, nil, nil, "", err
	}

	ch := make(chan string, 256)
	var wg sync.WaitGroup
	read := func(r io.Reader) {
		defer wg.Done()
		buf := make([]byte, 4096)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				ch <- string(buf[:n])
			}
			if err != nil {
				return
			}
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
		_ = stdin.Close()
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
	}
	return ch, stdin, stop, shell.Name, nil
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

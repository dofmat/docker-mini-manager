package main

import (
	"encoding/json"
	"os"
	"path/filepath"
)

type selectorState struct {
	CollapsedGroups map[string]bool `json:"collapsed_groups"`
}

func loadSelectorState() (selectorState, error) {
	path, err := selectorStatePath()
	if err != nil {
		return selectorState{}, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return selectorState{}, nil
		}
		return selectorState{}, err
	}

	var state selectorState
	if err := json.Unmarshal(data, &state); err != nil {
		return selectorState{}, err
	}
	if state.CollapsedGroups == nil {
		state.CollapsedGroups = make(map[string]bool)
	}
	return state, nil
}

func saveSelectorState(state selectorState) error {
	path, err := selectorStatePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func selectorStatePath() (string, error) {
	configDir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(configDir, "docker-log-viwer", "selector-state.json"), nil
}

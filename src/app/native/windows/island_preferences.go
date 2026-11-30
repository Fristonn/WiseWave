package windows

import (
	"os"
	"path/filepath"
)

func islandPreferenceFile() (string, error) {
	directory, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(directory, "WiseWave", "island-disabled"), nil
}

func islandDisabledPreference() bool {
	path, err := islandPreferenceFile()
	if err != nil {
		return false
	}
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (tray *TrayControl) SetIslandEnabled(enabled bool) error {
	tray.windowPreferencesMu.Lock()
	defer tray.windowPreferencesMu.Unlock()
	if tray.islandDisabled.Load() == !enabled {
		return nil
	}
	path, err := islandPreferenceFile()
	if err != nil {
		return err
	}
	if enabled {
		if err = os.Remove(path); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err = file.Close(); err != nil {
			return err
		}
	}
	tray.islandDisabled.Store(!enabled)
	if !enabled && tray.island != nil {
		tray.island.Close()
	}
	return nil
}

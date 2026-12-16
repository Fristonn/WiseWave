package storage

import (
	"os"
	"path/filepath"
)

func Path(filename string) (string, error) {
	dir, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "WiseWave", filename), nil
}

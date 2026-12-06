package player

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"

	"wisewave-runtime/desktop/accounts/storage"
	"wisewave-runtime/internal/secret"
)

const tasteFileLimit = 1 << 20

func tasteProfilePath() (string, error) {
	return storage.Path(filepath.Join("recommendations", "taste.dat"))
}

func (m *Music) ReadTaste() (string, error) {
	path, err := tasteProfilePath()
	if err != nil {
		return "", err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, tasteFileLimit+4097))
	if err != nil || len(data) > tasteFileLimit+4096 {
		return "", errors.New("invalid taste profile size")
	}
	if runtime.GOOS == "windows" {
		data, err = secret.Unprotect(data)
		if err != nil {
			return "", err
		}
	}
	if !validTaste(data) {
		return "", errors.New("invalid taste profile")
	}
	return string(data), nil
}

func validTaste(data []byte) bool {
	if len(data) > tasteFileLimit {
		return false
	}
	var header struct {
		Version int               `json:"version"`
		Tracks  []json.RawMessage `json:"tracks"`
		Related []json.RawMessage `json:"related"`
	}
	return json.Unmarshal(data, &header) == nil && header.Version == 1 && header.Tracks != nil && len(header.Tracks) <= 400 && len(header.Related) <= 32
}

func (m *Music) WriteTaste(profile string) error {
	data := []byte(profile)
	if !validTaste(data) {
		return errors.New("invalid taste profile")
	}
	path, err := tasteProfilePath()
	if err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		data, err = secret.Protect(data)
		if err != nil {
			return err
		}
	}
	if err = os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "taste-*.tmp")
	if err != nil {
		return err
	}
	temporary := file.Name()
	defer os.Remove(temporary)
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	if err = errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	if err = secret.RestrictPath(temporary); err != nil {
		return err
	}
	return os.Rename(temporary, path)
}

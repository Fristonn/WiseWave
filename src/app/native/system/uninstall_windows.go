package system

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

func RemoveUninstalledData() error {
	config, configErr := os.UserConfigDir()
	local, localErr := os.UserCacheDir()
	if err := errors.Join(configErr, localErr); err != nil {
		return err
	}
	return errors.Join(
		removeUserData(config, []string{
			"downloads", "recommendations", "listening.db", "listening.db-shm", "listening.db-wal",
			"spotify-account.json", "youtube-account.json", "startup-mode", "island-disabled", "window-state.json",
		}),
		removeUserData(local, []string{"WebView2", "audio", "lyrics", "error-logs"}),
	)
}

func removeUserData(base string, entries []string) error {
	if !filepath.IsAbs(base) || filepath.Dir(filepath.Clean(base)) == filepath.Clean(base) {
		return errors.New("invalid app data directory")
	}
	base, err := filepath.EvalSymlinks(base)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if filepath.Dir(base) == base {
		return errors.New("invalid resolved app data directory")
	}

	target := filepath.Join(base, "WiseWave")
	targetName, err := syscall.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	attributes, err := syscall.GetFileAttributes(targetName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if attributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attributes&syscall.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return errors.New("WiseWave data folder is not a regular directory")
	}
	resolved, err := filepath.EvalSymlinks(target)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.EqualFold(resolved, target) {
		return errors.New("WiseWave data folder points outside its normal location")
	}
	root, err := os.OpenRoot(target)
	if err != nil {
		return err
	}
	defer root.Close()

	var result error
	for _, entry := range entries {
		if !filepath.IsLocal(entry) || entry != filepath.Base(entry) || entry == "." {
			return errors.New("invalid WiseWave data entry")
		}
		result = errors.Join(result, root.RemoveAll(entry))
	}
	return result
}

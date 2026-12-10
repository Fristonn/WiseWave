//go:build !windows

package system

import "errors"

func RemoveUninstalledData() error {
	return errors.New("data removal is only available in the Windows uninstaller")
}

//go:build !windows

package player

import "os"

func openLocalAudio(path string) (*os.File, error) {
	return os.Open(path)
}

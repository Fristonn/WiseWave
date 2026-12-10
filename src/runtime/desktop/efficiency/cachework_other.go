//go:build !windows

package efficiency

func Interact() {}

func SetEnabled(bool)          {}
func RunCacheWork(work func()) { work() }
func AudioActive(bool)         {}
func WindowVisible(int, bool)  {}
func WindowClosed(int)         {}
func IslandIdle(int, bool)     {}

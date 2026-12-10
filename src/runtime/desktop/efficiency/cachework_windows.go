package efficiency

import (
	"runtime"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

var enabled atomic.Bool
var kernel = windows.NewLazySystemDLL("kernel32.dll")
var getThreadInformation = kernel.NewProc("GetThreadInformation")
var setThreadInformation = kernel.NewProc("SetThreadInformation")

const threadPowerThrottling = 3
const executionSpeed = 1

type powerState struct {
	version uint32
	control uint32
	state   uint32
}

func (s *powerState) read(thread windows.Handle) bool {
	ok, _, _ := getThreadInformation.Call(uintptr(thread), threadPowerThrottling, uintptr(unsafe.Pointer(s)), unsafe.Sizeof(*s))
	return ok != 0
}

func (s *powerState) apply(thread windows.Handle) bool {
	ok, _, _ := setThreadInformation.Call(uintptr(thread), threadPowerThrottling, uintptr(unsafe.Pointer(s)), unsafe.Sizeof(*s))
	return ok != 0
}

func RunCacheWork(work func()) {
	if !enabled.Load() || getThreadInformation.Find() != nil || setThreadInformation.Find() != nil {
		work()
		return
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		runtime.LockOSThread()
		reusable := true
		defer func() {
			if reusable {
				runtime.UnlockOSThread()
			}
		}()
		thread := windows.CurrentThread()
		previous := powerState{version: 1}
		if enabled.Load() && previous.read(thread) {
			eco := previous
			eco.control |= executionSpeed
			eco.state |= executionSpeed
			if eco != previous && eco.apply(thread) {
				defer func() { reusable = previous.apply(thread) }()
			}
		}
		work()
	}()
	<-done
}

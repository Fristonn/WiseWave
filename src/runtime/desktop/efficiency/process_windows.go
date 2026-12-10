package efficiency

import (
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const processPowerThrottling = 4
const idleDelay = 900 * time.Millisecond
const idleCleanupDelay = 30 * time.Second

var getProcessInformation = kernel.NewProc("GetProcessInformation")
var setProcessInformation = kernel.NewProc("SetProcessInformation")
var processPolicy struct {
	sync.Mutex
	windows           map[int]bool
	idleIsland        int
	audio             bool
	timer             *time.Timer
	generation        uint64
	attempted         bool
	prior             powerState
	owned             bool
	priorPriority     uint32
	idleCleanup       func()
	cleanupTimer      *time.Timer
	cleanupGeneration uint64
	cleanupDone       bool
}

func SetEnabled(value bool) {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	enabled.Store(value)
	updateProcessPolicy()
}

func SetIdleCleanup(cleanup func()) {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	cancelIdleCleanup()
	processPolicy.idleCleanup = cleanup
	updateIdleCleanup()
}

func IdleForCleanup() bool {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	return processPolicy.cleanupDone && mayUseEco()
}

func cancelIdleCleanup() {
	if processPolicy.cleanupTimer != nil {
		processPolicy.cleanupTimer.Stop()
		processPolicy.cleanupTimer = nil
	}
	processPolicy.cleanupGeneration++
	processPolicy.cleanupDone = false
}

func updateIdleCleanup() {
	if !mayUseEco() || processPolicy.idleCleanup == nil {
		if processPolicy.cleanupTimer != nil || processPolicy.cleanupDone {
			cancelIdleCleanup()
		}
		return
	}
	if processPolicy.cleanupTimer != nil || processPolicy.cleanupDone {
		return
	}
	generation := processPolicy.cleanupGeneration
	processPolicy.cleanupTimer = time.AfterFunc(idleCleanupDelay, func() {
		processPolicy.Lock()
		if generation != processPolicy.cleanupGeneration {
			processPolicy.Unlock()
			return
		}
		processPolicy.cleanupTimer = nil
		cleanup := processPolicy.idleCleanup
		run := cleanup != nil && mayUseEco()
		processPolicy.cleanupDone = run
		processPolicy.Unlock()
		if run {
			cleanup()
		}
	})
}

func Interact() {
	if !enabled.Load() {
		return
	}
	processPolicy.Lock()
	defer processPolicy.Unlock()
	if processPolicy.timer != nil {
		processPolicy.generation++
		processPolicy.timer.Stop()
		processPolicy.timer = nil
	}
	cancelIdleCleanup()
	processPolicy.attempted = false
	restoreProcessPolicy()
	updateProcessPolicy()
}

func WindowVisible(id int, visible bool) {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	if processPolicy.windows == nil {
		processPolicy.windows = make(map[int]bool)
	}
	processPolicy.windows[id] = visible
	updateProcessPolicy()
}

func WindowClosed(id int) {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	delete(processPolicy.windows, id)
	if processPolicy.idleIsland == id {
		processPolicy.idleIsland = 0
	}
	updateProcessPolicy()
}

func IslandIdle(id int, idle bool) {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	if idle {
		processPolicy.idleIsland = id
	} else if processPolicy.idleIsland == id {
		processPolicy.idleIsland = 0
	}
	updateProcessPolicy()
}

func AudioActive(active bool) {
	processPolicy.Lock()
	defer processPolicy.Unlock()
	processPolicy.audio = active
	updateProcessPolicy()
}

func mayUseEco() bool {
	if !enabled.Load() || processPolicy.audio || len(processPolicy.windows) == 0 {
		return false
	}
	for id, visible := range processPolicy.windows {
		if visible && id != processPolicy.idleIsland {
			return false
		}
	}
	return true
}

func updateProcessPolicy() {
	updateIdleCleanup()
	if !mayUseEco() {
		if processPolicy.timer != nil {
			processPolicy.generation++
			processPolicy.timer.Stop()
			processPolicy.timer = nil
		}
		processPolicy.attempted = false
		restoreProcessPolicy()
		return
	}
	if processPolicy.timer != nil || processPolicy.attempted {
		return
	}
	generation := processPolicy.generation
	processPolicy.timer = time.AfterFunc(idleDelay, func() {
		processPolicy.Lock()
		defer processPolicy.Unlock()
		if generation != processPolicy.generation {
			return
		}
		processPolicy.timer = nil
		if mayUseEco() {
			processPolicy.attempted = true
			applyIdleProcessPolicy()
		}
	})
}

func applyIdleProcessPolicy() {
	if !setProcessEco(true) || processPolicy.priorPriority != 0 {
		return
	}
	process := windows.CurrentProcess()
	current, err := windows.GetPriorityClass(process)
	if err != nil || (current != windows.NORMAL_PRIORITY_CLASS && current != windows.BELOW_NORMAL_PRIORITY_CLASS) {
		return
	}
	if windows.SetPriorityClass(process, windows.IDLE_PRIORITY_CLASS) == nil {
		processPolicy.priorPriority = current
	}
}

func restoreProcessPolicy() {
	if prior := processPolicy.priorPriority; prior != 0 {
		process := windows.CurrentProcess()
		current, err := windows.GetPriorityClass(process)
		if err == nil && (current != windows.IDLE_PRIORITY_CLASS || windows.SetPriorityClass(process, prior) == nil) {
			processPolicy.priorPriority = 0
		}
	}
	if processPolicy.owned {
		setProcessEco(false)
	}
}

func setProcessEco(on bool) bool {
	if getProcessInformation.Find() != nil || setProcessInformation.Find() != nil {
		return false
	}
	current := powerState{version: 1}
	h := uintptr(windows.CurrentProcess())
	if ok, _, _ := getProcessInformation.Call(h, processPowerThrottling, uintptr(unsafe.Pointer(&current)), unsafe.Sizeof(current)); ok == 0 {
		return false
	}
	next := current
	if on {
		next.control |= executionSpeed
		next.state |= executionSpeed
		if current == next {
			return true
		}
	} else {
		if current.control&current.state&executionSpeed == 0 {
			processPolicy.owned = false
			return true
		}
		next.control = current.control&^executionSpeed | processPolicy.prior.control&executionSpeed
		next.state = current.state&^executionSpeed | processPolicy.prior.state&executionSpeed
	}
	if ok, _, _ := setProcessInformation.Call(h, processPowerThrottling, uintptr(unsafe.Pointer(&next)), unsafe.Sizeof(next)); ok != 0 {
		if on && !processPolicy.owned {
			processPolicy.prior = current
		}
		processPolicy.owned = on
		return true
	}
	return false
}

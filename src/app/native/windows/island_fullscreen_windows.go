package windows

import (
	"log"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	islandForegroundEvent = 0x0003
	islandSwitchStart     = 0x0014
	islandSwitchEnd       = 0x0015
	islandMinimizeStart   = 0x0016
	islandMinimizeEnd     = 0x0017
	islandDesktopSwitch   = 0x0020
	islandWindowShow      = 0x8002
	islandWindowHide      = 0x8003
	islandLocationChange  = 0x800B
)

var (
	islandGetForeground     = islandUser32.NewProc("GetForegroundWindow")
	islandGetWindowProcess  = islandUser32.NewProc("GetWindowThreadProcessId")
	islandGetWindowRect     = islandUser32.NewProc("GetWindowRect")
	islandMonitorFromWindow = islandUser32.NewProc("MonitorFromWindow")
	islandGetMonitorInfo    = islandUser32.NewProc("GetMonitorInfoW")
	islandGetClass          = islandUser32.NewProc("GetClassNameW")
	islandIsVisible         = islandUser32.NewProc("IsWindowVisible")
	islandIsIconic          = islandUser32.NewProc("IsIconic")
	islandIsZoomed          = islandUser32.NewProc("IsZoomed")
	islandGetStyle          = islandUser32.NewProc("GetWindowLongW")
	islandSetEventHook      = islandUser32.NewProc("SetWinEventHook")
	islandUnhookEvent       = islandUser32.NewProc("UnhookWinEvent")
	islandFrameBounds       = windows.NewLazySystemDLL("dwmapi.dll").NewProc("DwmGetWindowAttribute")
	islandEventCallback     = windows.NewCallback(islandWindowEvent)
	islandEventWatches      = make(map[uintptr]*islandFullscreenWatch)
)

type islandFullscreenWatch struct {
	island     *IslandWindow
	hooks      []uintptr
	queued     bool
	retry      *time.Timer
	switching  bool
	foreground uintptr
}

func (watch *islandFullscreenWatch) start(island *IslandWindow) {
	watch.stop()
	watch.island = island
	for _, events := range [][2]uintptr{{islandForegroundEvent, islandDesktopSwitch}, {islandWindowShow, islandLocationChange}} {
		hook, _, err := islandSetEventHook.Call(events[0], events[1], 0, islandEventCallback, 0, 0, 2)
		if hook == 0 {
			log.Printf("island window events: %v", err)
			continue
		}
		watch.hooks = append(watch.hooks, hook)
		islandEventWatches[hook] = watch
	}
	watch.refresh()
	watch.recheck()
}

func (watch *islandFullscreenWatch) recheck() {
	if watch.retry != nil {
		watch.retry.Stop()
	}
	island := watch.island
	if island == nil || island.window == nil || island.window.IsDestroyed() {
		return
	}
	window := island.window
	watch.retry = time.AfterFunc(150*time.Millisecond, func() {
		window.Update(func() {
			if watch.island == island && island.window == window {
				watch.refresh()
			}
		})
	})
}

func (watch *islandFullscreenWatch) stop() {
	if watch.retry != nil {
		watch.retry.Stop()
		watch.retry = nil
	}
	for _, hook := range watch.hooks {
		delete(islandEventWatches, hook)
		islandUnhookEvent.Call(hook)
	}
	watch.hooks = nil
	watch.island = nil
	watch.queued = false
	watch.switching = false
	watch.foreground = 0
}

func (watch *islandFullscreenWatch) refresh() {
	island := watch.island
	if island == nil || island.window == nil || island.window.IsDestroyed() {
		return
	}
	if watch.switching || !island.state.activePlayback() {
		island.display(false)
		return
	}
	if island.parent == nil || island.parent.IsDestroyed() || island.parent.IsVisible() && !island.parent.IsMinimized() {
		island.display(false)
		return
	}
	foreground, _, _ := islandGetForeground.Call()
	watch.foreground = foreground
	if foreground == 0 || foreground == island.parent.NativeHandle() {
		island.display(false)
		return
	}
	if foreground == island.window.NativeHandle() {
		return
	}
	show := !islandShellForeground(foreground) && !islandFullscreenForeground(foreground, island.window.NativeHandle())
	island.display(show)
	if show && !island.suspended {
		island.centerOnMonitor(island.window)
	}
}

func islandShellForeground(hwnd uintptr) bool {
	var class [128]uint16
	islandGetClass.Call(hwnd, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "MultitaskingViewFrame", "TaskSwitcherWnd":
		return true
	}
	var processID uint32
	islandGetWindowProcess.Call(hwnd, uintptr(unsafe.Pointer(&processID)))
	if processID == 0 {
		return false
	}
	process, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, processID)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(process)
	var path [32768]uint16
	size := uint32(len(path))
	if windows.QueryFullProcessImageName(process, 0, &path[0], &size) != nil {
		return false
	}
	switch strings.ToLower(filepath.Base(windows.UTF16ToString(path[:size]))) {
	case "startmenuexperiencehost.exe", "searchhost.exe", "searchapp.exe", "searchui.exe", "shellexperiencehost.exe":
		return true
	default:
		return false
	}
}

func islandWindowEvent(hook, event, hwnd, object, child, thread, tick uintptr) uintptr {
	watch := islandEventWatches[hook]
	if watch == nil || watch.island == nil {
		return 0
	}
	switch event {
	case islandSwitchStart:
		watch.switching = true
	case islandSwitchEnd, islandDesktopSwitch:
		watch.switching = false
	case islandForegroundEvent, islandMinimizeStart, islandMinimizeEnd:
	case islandWindowShow, islandWindowHide, islandLocationChange:
		if object != 0 || child != 0 {
			return 0
		}
		foreground, _, _ := islandGetForeground.Call()
		if hwnd == 0 || foreground != hwnd && watch.foreground != hwnd {
			return 0
		}
	default:
		return 0
	}
	watch.recheck()
	if watch.queued {
		return 0
	}
	watch.queued = true
	island := watch.island
	window := island.window
	if window != nil && !window.IsDestroyed() {
		window.Update(func() {
			watch.queued = false
			if watch.island == island && island.window == window {
				watch.refresh()
			}
		})
	}
	return 0
}

type islandScreenRect struct{ left, top, right, bottom int32 }

func islandFullscreenForeground(foreground, overlay uintptr) bool {
	visible, _, _ := islandIsVisible.Call(foreground)
	minimized, _, _ := islandIsIconic.Call(foreground)
	if visible == 0 || minimized != 0 {
		return false
	}
	var class [128]uint16
	islandGetClass.Call(foreground, uintptr(unsafe.Pointer(&class[0])), uintptr(len(class)))
	switch windows.UTF16ToString(class[:]) {
	case "Progman", "WorkerW", "Shell_TrayWnd", "Shell_SecondaryTrayWnd":
		return false
	}
	monitor, _, _ := islandMonitorFromWindow.Call(foreground, 2)
	overlayMonitor, _, _ := islandMonitorFromWindow.Call(overlay, 2)
	if monitor == 0 || monitor != overlayMonitor {
		return false
	}
	styleIndex := int32(-16)
	style, _, _ := islandGetStyle.Call(foreground, uintptr(styleIndex))
	maximized, _, _ := islandIsZoomed.Call(foreground)
	if maximized != 0 && style&0x00C00000 != 0 {
		return false
	}
	var bounds islandScreenRect
	result, _, _ := islandGetWindowRect.Call(foreground, uintptr(unsafe.Pointer(&bounds)))
	if result == 0 {
		return false
	}
	var extended islandScreenRect
	frameResult, _, _ := islandFrameBounds.Call(foreground, 9, uintptr(unsafe.Pointer(&extended)), unsafe.Sizeof(extended))
	if frameResult == 0 {
		bounds = extended
	}
	info := struct {
		size    uint32
		monitor islandScreenRect
		work    islandScreenRect
		flags   uint32
	}{}
	info.size = uint32(unsafe.Sizeof(info))
	result, _, _ = islandGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info)))
	if result == 0 {
		return false
	}
	return bounds.left <= info.monitor.left+1 && bounds.top <= info.monitor.top+1 && bounds.right >= info.monitor.right-1 && bounds.bottom >= info.monitor.bottom-1
}

package windows

import (
	"math"
	"unsafe"

	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
)

var (
	islandUser32       = windows.NewLazySystemDLL("user32.dll")
	islandGDI32        = windows.NewLazySystemDLL("gdi32.dll")
	islandGetDPI       = islandUser32.NewProc("GetDpiForWindow")
	islandSetWindowPos = islandUser32.NewProc("SetWindowPos")
	islandSetRegion    = islandUser32.NewProc("SetWindowRgn")
	islandCreateRegion = islandGDI32.NewProc("CreatePolygonRgn")
	islandDeleteObject = islandGDI32.NewProc("DeleteObject")
)

type islandShape struct {
	window   uintptr
	geometry islandGeometry
	dpi      uintptr
	points   [54]islandRegionPoint
}

type islandRegionPoint struct{ x, y int32 }

func (shape *islandShape) apply(window *mygo.Window, geometry islandGeometry) {
	hwnd := window.NativeHandle()
	dpi, _, _ := islandGetDPI.Call(hwnd)
	if hwnd == 0 || dpi == 0 {
		return
	}
	if shape.window == hwnd && shape.dpi == dpi && shape.geometry == geometry {
		return
	}
	outline := geometry.outline()
	var points [54]islandRegionPoint
	if len(outline) > len(points) {
		return
	}
	for index, value := range outline {
		points[index] = islandRegionPoint{int32(math.Round(float64(value.X) * float64(dpi) / 96)), int32(math.Round(float64(value.Y) * float64(dpi) / 96))}
	}
	if shape.window == hwnd && shape.dpi == dpi && shape.points == points {
		shape.geometry = geometry
		return
	}
	region, _, _ := islandCreateRegion.Call(uintptr(unsafe.Pointer(&points[0])), uintptr(len(outline)), 1)
	if region == 0 {
		return
	}
	changed, _, _ := islandSetRegion.Call(hwnd, region, 0)
	if changed == 0 {
		islandDeleteObject.Call(region)
		return
	}
	shape.window, shape.geometry, shape.dpi, shape.points = hwnd, geometry, dpi, points
}

func (island *IslandWindow) centerOnMonitor(window *mygo.Window) int {
	hwnd := window.NativeHandle()
	if hwnd == 0 {
		return islandSurfaceWidth
	}
	movable := window.IsMovable()
	window.SetMovable(true)
	defer window.SetMovable(movable)
	var monitor uintptr
	if island.parent != nil && !island.parent.IsDestroyed() {
		if parentHwnd := island.parent.NativeHandle(); parentHwnd != 0 {
			monitor, _, _ = islandMonitorFromWindow.Call(parentHwnd, 2)
		}
	}
	if monitor == 0 {
		monitor, _, _ = islandMonitorFromWindow.Call(hwnd, 1)
	}
	var info struct {
		cbSize    uint32
		rcMonitor islandScreenRect
		rcWork    islandScreenRect
		dwFlags   uint32
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	if monitor == 0 {
		return islandSurfaceWidth
	}
	if ok, _, _ := islandGetMonitorInfo.Call(monitor, uintptr(unsafe.Pointer(&info))); ok == 0 {
		if island.hasDisplayRect {
			info.rcMonitor = island.displayRectCache
		} else {
			return islandSurfaceWidth
		}
	} else {
		island.displayRectCache = info.rcMonitor
		island.hasDisplayRect = true
	}
	mon := info.rcMonitor
	const swpNoSize = 0x0001
	const swpNoZOrder = 0x0004
	const swpNoActivate = 0x0010
	var bounds islandScreenRect
	if ok, _, _ := islandGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&bounds))); ok == 0 {
		return window.Bounds().Width
	}
	physX := mon.left + (mon.right-mon.left-(bounds.right-bounds.left))/2
	islandSetWindowPos.Call(hwnd, 0, uintptr(physX), uintptr(mon.top), 0, 0, swpNoSize|swpNoZOrder|swpNoActivate)
	return window.Bounds().Width
}

package windows

import (
	_ "embed"
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/windows"
)

//go:embed cursors/hand_grab.cur
var islandGrabCursorData []byte

//go:embed cursors/hand_grabbing.cur
var islandGrabbingCursorData []byte

var (
	islandCreateCursorResource = islandUser32.NewProc("CreateIconFromResourceEx")
	islandDestroyGrabCursor    = islandUser32.NewProc("DestroyCursor")
	islandSetGrabCursor        = islandUser32.NewProc("SetCursor")
	islandGetGrabCursor        = islandUser32.NewProc("GetCursor")
	islandLoadDefaultCursor    = islandUser32.NewProc("LoadCursorW")
	islandFindSurface          = islandUser32.NewProc("FindWindowExW")
	islandGrabPosition         = islandUser32.NewProc("GetCursorPos")
	islandGrabToClient         = islandUser32.NewProc("ScreenToClient")
	islandGrabWindowAtPoint    = islandUser32.NewProc("WindowFromPoint")
	islandGrabCallback         uintptr
	islandGrabWindows          = make(map[uintptr]*islandGrabCursor)
)

type islandGrabCursor struct {
	island                        *IslandWindow
	hwnd, handle, heldHandle, dpi uintptr
}

type islandGrabPoint struct{ x, y int32 }

func (cursor *islandGrabCursor) attach(island *IslandWindow) {
	cursor.destroy()
	if islandGrabCallback == 0 {
		islandGrabCallback = windows.NewCallback(islandGrabMessage)
	}
	name, _ := windows.UTF16PtrFromString("MyGoSurface")
	hwnd, _, _ := islandFindSurface.Call(island.window.NativeHandle(), 0, uintptr(unsafe.Pointer(name)), 0)
	if hwnd == 0 {
		return
	}
	cursor.hwnd, cursor.island = hwnd, island
	if result, _, _ := setCaptionSubclass.Call(hwnd, islandGrabCallback, 2, 0); result == 0 {
		cursor.destroy()
		return
	}
	islandGrabWindows[hwnd] = cursor
}

func (cursor *islandGrabCursor) update() bool {
	island := cursor.island
	if island == nil || island.suspended || cursor.hwnd == 0 {
		return false
	}
	dpi, _, _ := islandGetDPI.Call(cursor.hwnd)
	if dpi == 0 {
		return false
	}
	if !island.swipeDown {
		var point islandGrabPoint
		if result, _, _ := islandGrabPosition.Call(uintptr(unsafe.Pointer(&point))); result == 0 {
			return false
		}
		packed := uintptr(uint64(uint32(point.x)) | uint64(uint32(point.y))<<32)
		if hovered, _, _ := islandGrabWindowAtPoint.Call(packed); hovered != cursor.hwnd {
			return false
		}
		if result, _, _ := islandGrabToClient.Call(cursor.hwnd, uintptr(unsafe.Pointer(&point))); result == 0 {
			return false
		}
		x, y := float32(point.x)*96/float32(dpi), float32(point.y)*96/float32(dpi)
		phase := max(float32(0), min(float32(1), island.phase))
		padding := islandMix(12, 22, phase)
		if x < island.geometry.X+padding || x > island.geometry.X+island.geometry.W-padding || y < 0 || y > islandMix(42, 84, phase) || !island.geometry.contains(x, y) {
			return false
		}
	}
	if cursor.handle == 0 || cursor.heldHandle == 0 || cursor.dpi != dpi {
		handle := loadIslandCursor(islandGrabCursorData, int(dpi))
		heldHandle := loadIslandCursor(islandGrabbingCursorData, int(dpi))
		if handle == 0 || heldHandle == 0 {
			for _, created := range []uintptr{handle, heldHandle} {
				if created != 0 {
					islandDestroyGrabCursor.Call(created)
				}
			}
			return false
		}
		previous, previousHeld := cursor.handle, cursor.heldHandle
		cursor.handle, cursor.heldHandle, cursor.dpi = handle, heldHandle, dpi
		if island.swipeDown {
			islandSetGrabCursor.Call(heldHandle)
		} else {
			islandSetGrabCursor.Call(handle)
		}
		for _, old := range []uintptr{previous, previousHeld} {
			if old != 0 {
				islandDestroyGrabCursor.Call(old)
			}
		}
	} else if island.swipeDown {
		islandSetGrabCursor.Call(cursor.heldHandle)
	} else {
		islandSetGrabCursor.Call(cursor.handle)
	}
	return true
}

func (cursor *islandGrabCursor) destroy() {
	if cursor.hwnd != 0 {
		removeCaptionSubclass.Call(cursor.hwnd, islandGrabCallback, 2)
		delete(islandGrabWindows, cursor.hwnd)
	}
	if cursor.handle != 0 || cursor.heldHandle != 0 {
		current, _, _ := islandGetGrabCursor.Call()
		if current != 0 && (current == cursor.handle || current == cursor.heldHandle) {
			arrow, _, _ := islandLoadDefaultCursor.Call(0, 32512)
			islandSetGrabCursor.Call(arrow)
		}
		for _, handle := range []uintptr{cursor.handle, cursor.heldHandle} {
			if handle != 0 {
				islandDestroyGrabCursor.Call(handle)
			}
		}
	}
	*cursor = islandGrabCursor{}
}

func islandGrabMessage(hwnd, message, wParam, lParam, id, ref uintptr) uintptr {
	cursor := islandGrabWindows[hwnd]
	if cursor != nil && cursor.island != nil && (message == 0x0008 || message == 0x001F) {
		island := cursor.island
		island.swipeDown = false
		island.swipeMoved = true
		island.swipeOffset = 0
		if island.window != nil && !island.window.IsDestroyed() {
			island.window.Invalidate()
		}
	}
	if cursor != nil && message == 0x0082 {
		cursor.destroy()
		cursor = nil
	}
	if cursor != nil && message == 0x0020 && uint16(lParam) == 1 && cursor.update() {
		return 1
	}
	result, _, _ := defaultCaptionSubclass.Call(hwnd, message, wParam, lParam)
	if cursor != nil {
		switch message {
		case 0x0200, 0x0201, 0x0202, 0x0215:
			cursor.update()
		}
	}
	return result
}

func loadIslandCursor(data []byte, dpi int) uintptr {
	if len(data) < 6 || binary.LittleEndian.Uint16(data[2:4]) != 2 {
		return 0
	}
	count := int(binary.LittleEndian.Uint16(data[4:6]))
	if count == 0 || count > (len(data)-6)/16 {
		return 0
	}
	var selected []byte
	var hotspotX, hotspotY uint16
	for index := 0; index < count; index++ {
		entry := data[6+index*16 : 6+(index+1)*16]
		size, offset := int(binary.LittleEndian.Uint32(entry[8:12])), int(binary.LittleEndian.Uint32(entry[12:16]))
		if size <= len(selected) || offset < 6+count*16 || offset > len(data) || size > len(data)-offset {
			continue
		}
		selected = data[offset : offset+size]
		hotspotX, hotspotY = binary.LittleEndian.Uint16(entry[4:6]), binary.LittleEndian.Uint16(entry[6:8])
	}
	if len(selected) == 0 {
		return 0
	}
	resource := make([]byte, 4+len(selected))
	binary.LittleEndian.PutUint16(resource[:2], hotspotX)
	binary.LittleEndian.PutUint16(resource[2:4], hotspotY)
	copy(resource[4:], selected)
	edge := max(32, min(128, (32*dpi+48)/96))
	handle, _, _ := islandCreateCursorResource.Call(uintptr(unsafe.Pointer(&resource[0])), uintptr(len(resource)), 0, 0x00030000, uintptr(edge), uintptr(edge), 0)
	return handle
}

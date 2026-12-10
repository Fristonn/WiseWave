package windows

import (
	"log"
	"time"

	"github.com/egoist/mygo"
	"wisewave-runtime/desktop/efficiency"
)

const miniIdleLifetime = 15 * time.Second

var MiniVisibilityChanged = mygo.NewEvent[bool]("mini-visibility-changed")

type MiniWindow struct {
	parent     *mygo.Window
	window     *mygo.Window
	expiry     *time.Timer
	generation uint64
}

func (m *MiniWindow) Warm() {
	mygo.RunOnMain(func() {
		if m.visible() {
			return
		}
		m.ensureWindow()
		m.expireWhenIdle()
	})
}

func (m *MiniWindow) Open() {
	mygo.RunOnMain(m.open)
}

func (m *MiniWindow) Close() {
	mygo.RunOnMain(m.close)
}

func (m *MiniWindow) Toggle() {
	mygo.RunOnMain(func() {
		if m.visible() {
			m.close()
		} else {
			m.open()
		}
	})
}

func (m *MiniWindow) IsOpen() bool {
	open := false
	mygo.RunOnMain(func() { open = m.visible() })
	return open
}

func (m *MiniWindow) visible() bool {
	return m.window != nil && !m.window.IsDestroyed() && m.window.IsVisible()
}

func (m *MiniWindow) open() {
	efficiency.Interact()
	m.cancelExpiry()
	m.ensureWindow().Show()
}

func (m *MiniWindow) close() {
	if !m.visible() {
		return
	}
	m.window.Hide()
	m.expireWhenIdle()
}

func (m *MiniWindow) ensureWindow() *mygo.Window {
	if m.window != nil && !m.window.IsDestroyed() {
		return m.window
	}
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: "WiseWave Mini Player", Width: 300, Height: 328, MinWidth: 240, MinHeight: 268,
		UseContentSize: true, URL: "/?view=mini", Frameless: true, AlwaysOnTop: true, SkipTaskbar: true,
		BackgroundColor: "#000000", Hidden: true,
	})
	m.window = window
	window.Page().OnContextMenu(func(e *mygo.ContextMenuEvent) { e.PreventDefault() })
	window.OnShow(func() { m.emitVisibility(true) })
	window.OnHide(func() { m.emitVisibility(false) })
	window.OnClosed(func() {
		if m.window != window {
			return
		}
		m.window = nil
		m.cancelExpiry()
		m.emitVisibility(false)
	})
	return window
}

func (m *MiniWindow) emitVisibility(open bool) {
	if m.parent != nil && !m.parent.IsDestroyed() {
		if err := MiniVisibilityChanged.Emit(m.parent, open); err != nil {
			log.Printf("mini-player visibility: %v", err)
		}
	}
}

func (m *MiniWindow) cancelExpiry() {
	m.generation++
	if m.expiry != nil {
		m.expiry.Stop()
		m.expiry = nil
	}
}

func (m *MiniWindow) expireWhenIdle() {
	m.cancelExpiry()
	generation := m.generation
	m.expiry = time.AfterFunc(miniIdleLifetime, func() {
		mygo.RunOnMain(func() {
			if m.generation != generation || m.visible() || m.window == nil {
				return
			}
			m.window.Destroy()
		})
	})
}

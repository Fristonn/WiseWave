package windows

import (
	"github.com/egoist/mygo"
	"wisewave-runtime/desktop/efficiency"
)

var MainWindowVisibilityChanged = mygo.NewEvent[bool]("main-window-visibility-changed")

func observeMainWindowVisibility(w *mygo.Window) {
	publish := func(visible bool) {
		_ = MainWindowVisibilityChanged.Emit(w, visible)
	}
	refresh := func() { publish(mainWindowVisible(w)) }
	w.OnShow(refresh)
	w.OnRestore(func() { publish(true) })
	w.OnMinimize(func() { publish(false) })
	w.OnHide(func() { publish(false) })
}

func mainWindowVisible(w *mygo.Window) bool {
	return w != nil && !w.IsDestroyed() && w.IsVisible() && !w.IsMinimized()
}

func observeWindowEfficiency(w *mygo.Window) {
	id := w.ID()
	show := func() { efficiency.WindowVisible(id, true) }
	hide := func() { efficiency.WindowVisible(id, false) }
	refresh := func() { efficiency.WindowVisible(id, mainWindowVisible(w)) }
	w.OnShow(refresh)
	w.OnRestore(show)
	w.OnFocus(show)
	w.OnMinimize(hide)
	w.OnHide(hide)
	w.OnClosed(func() { efficiency.WindowClosed(id) })
	refresh()
}

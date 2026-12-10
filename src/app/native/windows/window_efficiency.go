package windows

import (
	"github.com/egoist/mygo"
	"wisewave-runtime/desktop/efficiency"
)

func observeWindowEfficiency(w *mygo.Window) {
	id := w.ID()
	show := func() { efficiency.WindowVisible(id, true) }
	hide := func() { efficiency.WindowVisible(id, false) }
	refresh := func() { efficiency.WindowVisible(id, !w.IsDestroyed() && w.IsVisible() && !w.IsMinimized()) }
	w.OnShow(refresh)
	w.OnRestore(show)
	w.OnFocus(show)
	w.OnMinimize(hide)
	w.OnHide(hide)
	w.OnClosed(func() { efficiency.WindowClosed(id) })
	refresh()
}

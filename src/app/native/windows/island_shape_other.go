//go:build !windows

package windows

import "github.com/egoist/mygo"

type islandShape struct{}

func (shape *islandShape) apply(window *mygo.Window, geometry islandGeometry) {}

func (island *IslandWindow) centerOnMonitor(window *mygo.Window) int {
	area := mygo.Screen.PrimaryDisplay().Bounds
	bounds := window.Bounds()
	width := bounds.Width
	movable := window.IsMovable()
	window.SetMovable(true)
	window.SetBounds(mygo.Rectangle{X: area.X + (area.Width-width)/2, Y: area.Y, Width: width, Height: bounds.Height})
	window.SetMovable(movable)
	return width
}

type islandScreenRect struct {
	left, top, right, bottom int32
}

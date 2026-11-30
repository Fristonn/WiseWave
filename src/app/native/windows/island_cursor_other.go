//go:build !windows

package windows

type islandGrabCursor struct{}

func (cursor *islandGrabCursor) attach(island *IslandWindow) {}
func (cursor *islandGrabCursor) update() bool                { return false }
func (cursor *islandGrabCursor) destroy()                    {}

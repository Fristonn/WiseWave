//go:build !windows

package windows

type islandFullscreenWatch struct{ island *IslandWindow }

func (watch *islandFullscreenWatch) start(island *IslandWindow) {
	watch.island = island
	watch.refresh()
}

func (watch *islandFullscreenWatch) stop() { watch.island = nil }

func (watch *islandFullscreenWatch) refresh() {
	if watch.island != nil {
		watch.island.display(true)
	}
}

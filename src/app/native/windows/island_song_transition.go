package windows

import (
	"time"

	"github.com/egoist/mygo/ui"
)

type islandSongTransition struct {
	track           IslandTrack
	artwork         *ui.Bitmap
	started         time.Time
	offset          float32
	direction       float32
	incoming        IslandTrack
	incomingArtwork *ui.Bitmap
}

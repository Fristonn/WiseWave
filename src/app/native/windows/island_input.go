package windows

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

func (island *IslandWindow) input(event ui.InputEvent) bool {
	if island.suspended {
		return false
	}
	if event.Kind != ui.InputScroll || event.Mods != 0 || event.DY == 0 {
		return false
	}
	if math.Signbit(island.scrollDelta) != math.Signbit(float64(event.DY)) {
		island.scrollDelta = 0
	}
	island.scrollDelta += float64(event.DY)
	steps := math.Trunc(island.scrollDelta / 40)
	if steps == 0 {
		return true
	}
	island.scrollDelta -= steps * 40
	volume := island.state.Volume
	if island.state.Muted {
		volume = 0
	}
	island.state.Volume = max(0, min(100, volume-max(-4, min(4, steps))*5))
	island.state.Muted = false
	island.volumeUntil = time.Now().Add(1200 * time.Millisecond)
	island.command("volume", island.state.Volume)
	return true
}

func (island *IslandWindow) songInput(event ui.InputEvent) bool {
	if island.suspended {
		return false
	}
	if island.input(event) {
		if island.swipeDown {
			island.swipeMoved = true
		}
		return true
	}
	phase := max(float32(0), min(float32(1), island.phase))
	x := event.X + island.geometry.X + islandMix(12, 22, phase)
	switch event.Kind {
	case ui.InputPointerDown:
		if event.Button != 0 || island.state.Loading || island.state.Track == nil || !island.songPendingUntil.IsZero() {
			return false
		}
		island.swipeDown = true
		island.swipeMoved = math.Abs(float64(island.songOffset)) > 2
		island.swipeStartX, island.swipeStartY = x, event.Y
		island.swipeStarted = event.Time
		island.swipeTrack = island.trackID()
		island.swipeOffset = island.songOffset
		island.target = 1
		return true
	case ui.InputPointerMove:
		if !island.swipeDown {
			return false
		}
		dx, dy := x-island.swipeStartX, event.Y-island.swipeStartY
		if dx*dx+dy*dy >= 16 {
			island.swipeMoved = true
		}
		if math.Abs(float64(dx)) > math.Abs(float64(dy))*1.3 {
			island.swipeOffset = islandSwipeDistance(dx, dx < 0 && island.state.HasNext || dx > 0 && island.state.HasPrevious)
		} else {
			island.swipeOffset = 0
		}
		return true
	case ui.InputPointerUp:
		if !island.swipeDown || event.Button != 0 {
			return false
		}
		island.swipeDown = false
		dx, dy := x-island.swipeStartX, event.Y-island.swipeStartY
		island.swipeOffset = 0
		elapsed := event.Time.Sub(island.swipeStarted)
		if math.Abs(float64(dx)) >= 80 && math.Abs(float64(dx)) > math.Abs(float64(dy))*1.4 && elapsed >= 0 && elapsed < 2*time.Second && island.swipeTrack == island.trackID() && !island.state.Loading {
			if dx < 0 && island.state.HasNext {
				island.swipeOffset = islandSwipeDistance(dx, true)
				island.command("next", 0)
			} else if dx > 0 && island.state.HasPrevious {
				island.swipeOffset = islandSwipeDistance(dx, true)
				island.command("previous", 0)
			}
		} else if !island.swipeMoved && dx*dx+dy*dy < 16 && elapsed > 0 && elapsed <= 450*time.Millisecond && island.swipeTrack == island.trackID() && !island.state.Loading && x >= island.geometry.X+islandMix(12, 22, phase) && x <= island.geometry.X+island.geometry.W-islandMix(12, 22, phase) && event.Y >= 0 && event.Y <= islandMix(42, 84, phase) && island.geometry.contains(x, event.Y) {
			island.restoreMain()
		}
		return true
	}
	return false
}

func islandSwipeDistance(distance float32, available bool) float32 {
	limit := float64(88)
	if !available {
		limit = 20
	}
	return float32(limit * math.Tanh(float64(distance)/limit))
}

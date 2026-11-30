package windows

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

type islandSpectrum struct {
	levels  [7]float32
	start   [7]float32
	active  bool
	changed time.Time
}

func (spectrum *islandSpectrum) levelsAt(c *ui.Context, active, reduced bool) [7]float32 {
	now := c.Now()
	if reduced {
		*spectrum = islandSpectrum{}
		for index := range spectrum.levels {
			spectrum.levels[index] = 4
		}
		return spectrum.levels
	}
	if spectrum.changed.IsZero() || spectrum.active != active {
		spectrum.start = spectrum.levels
		for index := range spectrum.start {
			spectrum.start[index] = max(4, spectrum.start[index])
		}
		spectrum.active, spectrum.changed = active, now
	}
	duration := 380 * time.Millisecond
	if active {
		duration = 140 * time.Millisecond
	}
	progress := min(float32(1), max(float32(0), float32(now.Sub(spectrum.changed))/float32(duration)))
	blend := progress * progress * (3 - 2*progress)
	settling := false
	for index := range spectrum.levels {
		target := float32(4)
		if active {
			wave := math.Sin(float64(now.UnixMilli())*.008 + float64(index)*1.7)
			target = 5 + float32((wave+1)*.5)*float32(8+index%3*3)
		}
		spectrum.levels[index] = islandMix(spectrum.start[index], target, blend)
		settling = settling || spectrum.start[index] > 4
	}
	if progress < 1 && (active || settling) {
		c.After(time.Second / 30)
	}
	return spectrum.levels
}

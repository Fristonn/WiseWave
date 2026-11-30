package windows

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

type islandMarquee struct {
	content string
	trackID string
	started time.Time
	width   float32
	size    float32
	weight  int
	font    string
}

func (marquee *islandMarquee) text(c *ui.Context, key, trackID, content string, rect ui.Rect, size float32, weight int, color ui.Color, alpha float32, animate bool) {
	font := c.Theme().Font
	if marquee.content != content || marquee.size != size || marquee.weight != weight || marquee.font != font {
		marquee.width, _ = c.MeasureText(0, ui.Span{Text: content, Font: font, Size: size, Weight: weight})
		marquee.size, marquee.weight, marquee.font = size, weight, font
	}
	width := marquee.width
	if marquee.content != content || marquee.trackID != trackID || !animate || width <= rect.W {
		marquee.content, marquee.trackID = content, trackID
		marquee.started = time.Time{}
	}
	shift := float32(0)
	if animate && width > rect.W {
		if marquee.started.IsZero() {
			marquee.started = c.Now()
		}
		const pause = .9
		const speed = 28
		cycle := pause + float64(width+32)/speed
		elapsed := math.Mod(c.Now().Sub(marquee.started).Seconds(), cycle)
		if elapsed < pause {
			c.After(time.Duration((pause - elapsed) * float64(time.Second)))
		} else {
			shift = float32((elapsed - pause) * speed)
			c.AnimationFrame()
		}
	}
	ui.Box(c.Key(key)).Absolute().Left(rect.X).Top(rect.Y).Size(rect.W, rect.H).Clip().Opacity(alpha).Children(func() {
		ui.Text(c.Key("primary"), content).Absolute().Left(-shift).Top(0).Size(max(rect.W, width+1), rect.H).FontSize(size).FontWeight(weight).SingleLine().TextColor(color)
		if shift > 0 {
			ui.Text(c.Key("continuation"), content).Absolute().Left(width+32-shift).Top(0).Size(width+1, rect.H).FontSize(size).FontWeight(weight).SingleLine().TextColor(color).Role(ui.RoleNone)
		}
		if width > rect.W {
			fade := min(float32(10), rect.W/4)
			ui.Box(c.Key("edge-fades")).Fill().Role(ui.RoleNone).Draw(func(p *ui.Painter, bounds ui.Rect) {
				if shift > .5 {
					p.FillGradient(ui.Rect{X: bounds.X, Y: bounds.Y, W: fade, H: bounds.H}, ui.LinearGradient{From: ui.RGB(0, 0, 0), To: ui.Transparent, Angle: 90}, 0)
				}
				p.FillGradient(ui.Rect{X: bounds.X + bounds.W - fade, Y: bounds.Y, W: fade, H: bounds.H}, ui.LinearGradient{From: ui.Transparent, To: ui.RGB(0, 0, 0), Angle: 90}, 0)
			})
		}
	})
}

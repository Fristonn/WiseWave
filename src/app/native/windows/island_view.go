package windows

import (
	"fmt"
	"math"
	"time"

	"github.com/egoist/mygo/ui"
)

var islandSpring = ui.SpringOptions{Duration: 270 * time.Millisecond, Bounce: .08, Precision: .0005}

func (island *IslandWindow) view(c *ui.Context) {
	c.Root().Background(ui.Transparent)
	if island.suspended {
		return
	}
	root := ui.Box(c.Key(island.appearance)).Fill().Background(ui.Transparent).Label("WiseWave island").HandleInput(island.input)
	now := c.Now()
	timelineLoading := island.state.Loading || island.state.Buffering
	if timelineLoading {
		if island.bufferStarted.IsZero() {
			island.bufferStarted = now
		}
	} else {
		island.bufferStarted = time.Time{}
	}
	firstFrame := island.fadeStarted.IsZero()
	if firstFrame {
		island.fadeStarted = now
		island.titleMarquee.started = time.Time{}
		island.artistMarquee.started = time.Time{}
	}
	if !island.state.ReducedMotion && !c.Preferences().ReduceMotion {
		progress := min(float32(1), float32(now.Sub(island.fadeStarted).Seconds()/.22))
		root.Opacity(progress * progress * (3 - 2*progress))
		if progress < 1 {
			c.AnimationFrame()
		}
	}
	width, _ := c.Size()
	x, y, over := root.PointerPosition()
	inside := over && island.geometry.contains(x, y)
	idle := !island.efficiencyFocus && !inside && !island.swipeDown && !island.seeking && !island.keyboardFocus && !island.state.Playing && !timelineLoading && island.songTransition.started.IsZero()
	if !idle {
		island.setEfficiencyIdle(false)
	}
	if inside || island.swipeDown || island.seeking || island.keyboardFocus {
		island.target = 1
		island.leaveAt = time.Time{}
	} else if island.target != 0 && island.leaveAt.IsZero() {
		island.leaveAt = now.Add(250 * time.Millisecond)
	}
	if !island.leaveAt.IsZero() {
		if now.Before(island.leaveAt) {
			c.After(island.leaveAt.Sub(now))
		} else {
			island.target = 0
			island.leaveAt = time.Time{}
		}
	}
	if root.Shortcut(0, ui.KeyEscape) {
		island.close()
		return
	}
	previous := island.phase
	motionTarget := island.target
	if firstFrame {
		motionTarget = 0
		c.AnimationFrame()
	}
	phase := root.Spring("morph", motionTarget, islandSpring)
	if island.state.ReducedMotion || c.Preferences().ReduceMotion {
		phase = island.target
	}
	moving := math.Abs(float64(phase-island.target)) > .001 || math.Abs(float64(previous-phase)) > .001
	if !moving {
		phase = island.target
	}
	island.phase = phase
	island.setEfficiencyIdle(idle && !moving && phase == 0)
	island.geometry = newIslandGeometry(width, phase)
	geometry := island.geometry
	if island.window != nil && !island.window.IsDestroyed() {
		island.shape.apply(island.window, geometry)
	}
	alpha := max(float32(0), min(float32(1), phase))
	island.keyboardFocus = false
	if !island.songPendingUntil.IsZero() {
		if now.Before(island.songPendingUntil) {
			c.After(island.songPendingUntil.Sub(now))
		} else {
			island.songPendingUntil = time.Time{}
			island.swipeOffset = 0
			island.songDirection = 0
		}
	}
	var swipeOffset float32
	if island.swipeDown {
		swipeOffset = root.Jump("song-offset", island.swipeOffset)
	} else {
		swipeOffset = root.Spring("song-offset", island.swipeOffset, ui.SpringOptions{Duration: 240 * time.Millisecond, Bounce: 0})
	}
	if island.state.ReducedMotion || c.Preferences().ReduceMotion {
		swipeOffset = root.Jump("song-offset", 0)
	}
	island.songOffset = swipeOffset
	root.Draw(func(p *ui.Painter, _ ui.Rect) { p.FillPath(geometry.path(), ui.RGB(0, 0, 0)) })
	root.Children(func() {
		ui.Box(c.Key("contents")).Absolute().Left(geometry.X).Top(0).Size(geometry.W, geometry.H).Radius(geometry.Radius).Clip().Children(func() {
			local := geometry
			local.X = 0
			island.header(c, local, alpha, swipeOffset)
			if alpha > .08 {
				island.controls(c, local, alpha, now)
			}
		})
	})
	if !inside && !island.seeking && !island.swipeDown && !island.keyboardFocus && island.target != 0 && island.leaveAt.IsZero() {
		island.leaveAt = now.Add(250 * time.Millisecond)
		c.After(250 * time.Millisecond)
	}
	if (island.state.Playing || timelineLoading) && !island.state.ReducedMotion && !c.Preferences().ReduceMotion {
		c.After(time.Second / 30)
	}
}

func (island *IslandWindow) header(c *ui.Context, geometry islandGeometry, alpha, offset float32) {
	padding := islandMix(12, 22, alpha)
	header := ui.Box(c.Key("song")).Absolute().Left(geometry.X+padding).Top(0).Size(geometry.W-2*padding, islandMix(42, 84, alpha)).Label("Slide song to change track").Role(ui.RoleButton).Focusable().Cursor(ui.CursorGrab).HandleInput(island.songInput)
	if header.FocusVisible() {
		island.keyboardFocus = true
	}
	if header.Shortcut(0, ui.KeyEnter) {
		island.restoreMain()
	}
	if header.Shortcut(0, ui.KeySpace) && island.state.Track != nil && !island.state.Loading {
		island.command("toggle", 0)
	}
	artSize := islandMix(28, 56, alpha)
	artTop := islandMix(7, 22, alpha)
	reducedSpectrum := island.state.ReducedMotion || c.Preferences().ReduceMotion
	spectrumLevels := island.spectrum.levelsAt(c, island.state.Playing && !island.state.Loading && !island.state.Buffering, reducedSpectrum)
	spectrumColor := island.spectrumColorAt(c.Now(), reducedSpectrum)
	if !reducedSpectrum && !island.artAccentStarted.IsZero() && c.Now().Sub(island.artAccentStarted) < islandAccentBlendDuration {
		c.AnimationFrame()
	}
	header.Draw(func(p *ui.Painter, rect ui.Rect) {
		island.grabCursor.update()
		for index := 0; index < 7; index++ {
			height := spectrumLevels[index]
			loading := island.state.Loading || island.state.Buffering
			barColor := spectrumColor
			if loading {
				shine := float32(.5)
				if !island.state.ReducedMotion && !c.Preferences().ReduceMotion {
					phase := math.Mod(c.Now().Sub(island.bufferStarted).Seconds()/1.3, 1)
					shine = max(float32(0), 1-float32(math.Abs(float64(index)/6-phase*2.2+.6))*2)
				}
				barColor = ui.RGB(80, 80, 85).Mix(ui.RGB(220, 220, 225), shine)
			}
			y := rect.Y + islandMix(21, 50, alpha)
			p.Fill(ui.Rect{X: rect.X + rect.W - 33 + float32(index)*5, Y: y - height/2, W: 3, H: height}, barColor, 1.5)
		}
	})
	header.Children(func() {
		reduced := island.state.ReducedMotion || c.Preferences().ReduceMotion
		transition := &island.songTransition
		if !transition.started.IsZero() && c.Now().Sub(transition.started) >= 280*time.Millisecond {
			if !reduced && island.state.Track != nil && island.state.Track.ID != transition.incoming.ID {
				direction := island.songDirection
				if direction == 0 {
					direction = -1
				}
				*transition = islandSongTransition{track: transition.incoming, artwork: transition.incomingArtwork, incoming: *island.state.Track, started: c.Now(), direction: direction}
				island.songDirection = 0
			} else {
				*transition = islandSongTransition{}
			}
		}
		currentTrack, currentArtwork := island.state.Track, island.artwork
		blend := float32(1)
		if !transition.started.IsZero() && !reduced {
			currentTrack = &transition.incoming
			if island.state.Track != nil && currentTrack.ID == island.state.Track.ID {
				transition.incomingArtwork = island.artwork
			}
			currentArtwork = transition.incomingArtwork
			progress := min(float32(1), max(float32(0), float32(c.Now().Sub(transition.started).Seconds()/.28)))
			blend = progress * progress * (3 - 2*progress)
			if progress < 1 {
				c.AnimationFrame()
				outgoingOffset := transition.offset + transition.direction*18*blend
				ui.Box(c.Key("outgoing-song")).Absolute().Left(0).Top(0).Size(geometry.W-2*padding-42, islandMix(42, 84, alpha)).Clip().Opacity((1 - blend) * (1 - min(float32(.3), float32(math.Abs(float64(transition.offset)))/240))).Children(func() {
					island.songContent(c, geometry, alpha, outgoingOffset, &transition.track, transition.artwork, false, false, artSize, artTop)
				})
				offset = -transition.direction * 18 * (1 - blend)
			} else {
				*transition = islandSongTransition{}
			}
		} else {
			*transition = islandSongTransition{}
		}
		opacity := blend * (1 - min(float32(.3), float32(math.Abs(float64(offset)))/240))
		ui.Box(c.Key("current-song")).Absolute().Left(0).Top(0).Size(geometry.W-2*padding-42, islandMix(42, 84, alpha)).Clip().Opacity(opacity).Children(func() {
			island.songContent(c, geometry, alpha, offset, currentTrack, currentArtwork, blend == 1 && !island.swipeDown && island.songPendingUntil.IsZero(), currentTrack == island.state.Track || currentTrack != nil && island.state.Track != nil && currentTrack.ID == island.state.Track.ID, artSize, artTop)
		})
		edges := ui.Box(c.Key("song-slide-edges")).Absolute().Left(0).Top(0).Size(geometry.W-2*padding-42, islandMix(42, 84, alpha)).Role(ui.RoleNone)
		edgeTarget := float32(0)
		if !reduced && (math.Abs(float64(offset)) > 2 || !transition.started.IsZero()) {
			edgeTarget = 1
		}
		edgeAlpha := edges.Spring("visibility", edgeTarget, ui.SpringOptions{Duration: 160 * time.Millisecond})
		if reduced {
			edgeAlpha = edges.Jump("visibility", 0)
		}
		if edgeAlpha > .001 {
			edges.Opacity(edgeAlpha).Draw(func(p *ui.Painter, rect ui.Rect) {
				fadeWidth := min(float32(18), rect.W/5)
				p.FillGradient(ui.Rect{X: rect.X, Y: rect.Y, W: fadeWidth, H: rect.H}, ui.LinearGradient{From: ui.RGB(0, 0, 0), To: ui.Transparent, Angle: 90}, 0)
				p.FillGradient(ui.Rect{X: rect.X + rect.W - fadeWidth, Y: rect.Y, W: fadeWidth, H: rect.H}, ui.LinearGradient{From: ui.Transparent, To: ui.RGB(0, 0, 0), Angle: 90}, 0)
			})
		}
	})
}

func (island *IslandWindow) songContent(c *ui.Context, geometry islandGeometry, alpha, offset float32, track *IslandTrack, artwork *ui.Bitmap, marquee, current bool, artSize, artTop float32) {
	artOpacity := float32(1)
	if current && artwork != nil && !island.artworkStarted.IsZero() && !island.state.ReducedMotion && !c.Preferences().ReduceMotion {
		progress := min(float32(1), max(float32(0), float32(c.Now().Sub(island.artworkStarted).Seconds()/.16)))
		artOpacity = progress * progress * (3 - 2*progress)
		if progress < 1 {
			c.AnimationFrame()
		}
	}
	artBox := ui.Box(c.Key("artwork")).Absolute().Left(offset).Top(artTop).Size(artSize, artSize)
	artBox.Draw(func(p *ui.Painter, art ui.Rect) {
		p.Clip(art, islandMix(6, 11, alpha), func() {
			p.Fill(art, ui.RGB(28, 28, 30), 0)
			if artwork == nil || artOpacity < 1 {
				islandIcon(p, "music", ui.Rect{X: art.X + art.W*.2, Y: art.Y + art.H*.2, W: art.W * .6, H: art.H * .6}, ui.RGB(175, 175, 185))
			}
		})
	})
	if artwork != nil {
		artBox.Children(func() {
			ui.Box(c.Key("image")).Fill().Opacity(artOpacity).Draw(func(p *ui.Painter, art ui.Rect) {
				p.Clip(art, islandMix(6, 11, alpha), func() { p.Image(artwork, art, ui.Cover) })
			})
		})
	}
	if alpha > .08 {
		title, artist := "WiseWave", "nothing playing"
		if track != nil {
			title, artist = track.Title, track.Artist
		}
		ui.Box(c.Key("metadata")).Fill().Children(func() {
			padding := islandMix(12, 22, alpha)
			width := max(float32(1), geometry.W-2*padding-114)
			animate := marquee && island.phase == 1 && island.target == 1 && !island.state.ReducedMotion && !c.Preferences().ReduceMotion
			trackID := ""
			if track != nil {
				trackID = track.ID
			}
			titleMarquee, artistMarquee := &island.titleMarquee, &island.artistMarquee
			if !marquee {
				titleMarquee, artistMarquee = &islandMarquee{}, &islandMarquee{}
			}
			titleMarquee.text(c, "title", trackID, title, ui.Rect{X: 70 + offset, Y: 29, W: width, H: 22}, 14, 600, ui.RGB(255, 255, 255), alpha, animate)
			artistMarquee.text(c, "artist", trackID, artist, ui.Rect{X: 70 + offset, Y: 51, W: width, H: 18}, 12, 400, ui.RGB(152, 152, 157), alpha, animate)
		})
	} else {
		island.titleMarquee.started = time.Time{}
		island.artistMarquee.started = time.Time{}
	}
}

func (island *IslandWindow) controls(c *ui.Context, geometry islandGeometry, alpha float32, now time.Time) {
	ready := alpha > .8 && island.target > 0
	timelineLoading := island.state.Loading || island.state.Buffering
	if island.seekPending {
		if now.After(island.seekUntil) {
			island.seekPending = false
			island.seekValue = island.state.Position
		} else {
			c.After(island.seekUntil.Sub(now))
		}
	}
	wasSeeking := island.seeking
	timelineLabel := "Song position"
	if timelineLoading {
		timelineLabel = "buffering song"
		if island.state.Loading {
			timelineLabel = "loading selected song"
		}
	}
	slider := ui.SliderBase(c.Key("timeline"), &island.seekValue, 0, max(1, island.state.Duration)).Absolute().Left(geometry.X+22).Top(geometry.H-108).Size(max(1, geometry.W-44), 26).Label(timelineLabel).Step(1).Disabled(!ready || island.state.Track == nil || timelineLoading || island.state.Duration <= 0).Opacity(alpha).Cursor(ui.CursorPointer).HandleInput(island.input)
	pressed := slider.Pressed() || slider.Dragging()
	changed := slider.Changed()
	if !changed && !pressed && !wasSeeking && !island.seekPending {
		island.seekValue = island.state.Position
	}
	slider.Range(0, max(1, island.state.Duration), island.seekValue)
	if (pressed || changed) && !wasSeeking {
		island.seekTrack = island.trackID()
	}
	island.seeking = pressed
	if !pressed && (wasSeeking || changed) {
		island.commitSeek()
	}
	if slider.FocusVisible() {
		island.keyboardFocus = true
	}
	timelineTarget := float32(6)
	if ready && island.state.Track != nil && island.state.Duration > 0 && !timelineLoading && (slider.Hovered() || pressed || slider.FocusVisible()) {
		timelineTarget = 12
	}
	timelineHeight := slider.Spring("thickness", timelineTarget, ui.SpringOptions{Duration: 180 * time.Millisecond})
	if island.state.ReducedMotion || c.Preferences().ReduceMotion {
		timelineHeight = timelineTarget
	}
	position := max(0, min(island.seekValue, island.state.Duration))
	shimmerPosition, shimmerAlpha, timeAlpha := float32(0), float32(.65), alpha
	if timelineLoading && !island.state.ReducedMotion && !c.Preferences().ReduceMotion {
		phase := float32(math.Mod(now.Sub(island.bufferStarted).Seconds()/1.3, 1))
		shimmerPosition = -1.15 + 2.3*min(float32(1), phase/.76)
		shimmerAlpha = max(float32(0), min(float32(1), min(phase/.12, (.86-phase)/.1)))
		timeAlpha *= .35 + .47*float32((1-math.Cos(float64(phase)*2*math.Pi))/2)
	}
	slider.Draw(func(p *ui.Painter, rect ui.Rect) {
		line := ui.Rect{X: rect.X, Y: rect.Y + (rect.H-timelineHeight)/2, W: rect.W, H: timelineHeight}
		p.Fill(line, ui.RGB(56, 56, 58), timelineHeight/2)
		if timelineLoading {
			p.Clip(line, timelineHeight/2, func() {
				shine := line
				shine.X += line.W * shimmerPosition
				p.FillGradient(shine, ui.LinearGradient{Angle: 90, Stops: []ui.GradientStop{
					{Color: ui.Transparent, At: .08},
					{Color: ui.RGB(255, 255, 255).Alpha(.08 * shimmerAlpha), At: .28},
					{Color: ui.RGB(255, 255, 255).Alpha(.58 * shimmerAlpha), At: .5},
					{Color: ui.RGB(255, 255, 255).Alpha(.08 * shimmerAlpha), At: .72},
					{Color: ui.Transparent, At: .92},
				}}, timelineHeight/2)
			})
			return
		}
		if island.state.Duration > 0 && position > 0 {
			p.Clip(line, timelineHeight/2, func() {
				p.Fill(ui.Rect{X: line.X, Y: line.Y, W: line.W * float32(position/island.state.Duration), H: line.H}, ui.RGB(209, 209, 214), timelineHeight/2)
			})
		}
	})
	ui.Text(c.Key("elapsed"), islandTime(position)).Absolute().Left(geometry.X + 22).Top(geometry.H - 78).Width(50).Height(15).FontSize(10).TextColor(ui.RGB(142, 142, 147)).Opacity(timeAlpha)
	ui.Text(c.Key("duration"), islandTime(island.state.Duration)).Absolute().Left(geometry.X + geometry.W - 72).Top(geometry.H - 78).Width(50).Height(15).TextAlign(ui.End).FontSize(10).TextColor(ui.RGB(142, 142, 147)).Opacity(timeAlpha)
	playIcon, playLabel := "play", "Play"
	if island.state.Playing {
		playIcon, playLabel = "pause", "Pause"
	}
	repeatIcon, repeatLabel := "repeat", "Repeat off; repeat one song"
	switch island.state.RepeatMode {
	case "track":
		repeatIcon, repeatLabel = "repeat-one", "Repeat one song; repeat all songs"
	case "queue":
		repeatIcon, repeatLabel = "repeat", "Repeat all songs; turn repeat off"
	}
	buttons := []struct {
		icon, label, action string
		size                float32
		enabled             bool
		active              bool
	}{
		{repeatIcon, repeatLabel, "repeat", 20, island.state.Track != nil, false},
		{"previous", "Previous song", "previous", 26, island.state.HasPrevious, false},
		{playIcon, playLabel, "toggle", 26, island.state.Track != nil, false},
		{"next", "Next song", "next", 26, island.state.HasNext, false},
		{"like", "Like song", "like", 20, island.state.Track != nil, island.state.Liked},
	}
	for index, button := range buttons {
		spacing := min(float32(58), (geometry.W-80)/4)
		x := geometry.X + geometry.W/2 + float32(index-2)*spacing - 20
		island.button(c, button.action, button.label, button.icon, ui.Rect{X: x, Y: geometry.H - 60, W: 40, H: 40}, button.size, alpha, ready && button.enabled && !island.state.Loading, button.active)
	}
	feedback := island.errorText
	if now.Before(island.volumeUntil) {
		feedback = fmt.Sprintf("volume %.0f%%", island.state.Volume)
		c.After(island.volumeUntil.Sub(now))
	}
	if feedback != "" {
		ui.Text(c.Key("feedback"), feedback).Absolute().Left(geometry.X + 54).Top(geometry.H - 16).Width(geometry.W - 108).Height(13).TextAlign(ui.Center).SingleLine().FontSize(10).TextColor(ui.RGB(142, 142, 147)).Opacity(alpha)
	}
}

func (island *IslandWindow) button(c *ui.Context, action, label, icon string, rect ui.Rect, size, alpha float32, enabled, active bool) {
	if action == "like" && active {
		label = "Unlike song"
	}
	button := ui.Box(c.Key(action)).Absolute().Left(rect.X).Top(rect.Y).Size(rect.W, rect.H).Role(ui.RoleButton).Label(label).Focusable().Disabled(!enabled).Cursor(ui.CursorPointer).Opacity(alpha)
	button.Draw(func(p *ui.Painter, bounds ui.Rect) {
		variant := icon
		color := ui.RGB(255, 255, 255)
		if !enabled || action == "repeat" && island.state.RepeatMode != "track" && island.state.RepeatMode != "queue" {
			color = color.Alpha(.3)
		}
		if active {
			color = ui.RGB(241, 131, 161)
			if icon == "like" {
				variant = "liked"
			}
		}
		islandIcon(p, variant, ui.Rect{X: bounds.X + (bounds.W-size)/2, Y: bounds.Y + (bounds.H-size)/2, W: size, H: size}, color)
	})
	if button.FocusVisible() {
		island.keyboardFocus = true
		button.Border(1, ui.RGB(180, 180, 190)).Radius(8)
	}
	if button.Clicked() {
		island.command(action, 0)
	}
}

func islandTime(seconds float64) string {
	value := int(max(0, seconds))
	return fmt.Sprintf("%d:%02d", value/60, value%60)
}

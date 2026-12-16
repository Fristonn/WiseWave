package windows

import (
	"context"
	"log"
	"math"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"wisewave-runtime/desktop/efficiency"
)

type IslandTrack struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Artist      string `json:"artist"`
	AlbumArtURL string `json:"album_art_url"`
}

type IslandState struct {
	Track         *IslandTrack `json:"track"`
	Playing       bool         `json:"playing"`
	Position      float64      `json:"position"`
	Duration      float64      `json:"duration"`
	Volume        float64      `json:"volume"`
	Muted         bool         `json:"muted"`
	HasPrevious   bool         `json:"hasPrevious"`
	HasNext       bool         `json:"hasNext"`
	RepeatMode    string       `json:"repeatMode"`
	Liked         bool         `json:"liked"`
	Loading       bool         `json:"loading"`
	Buffering     bool         `json:"buffering"`
	ReducedMotion bool         `json:"reducedMotion"`
}

func (state IslandState) activePlayback() bool {
	return state.Track != nil && state.Track.ID != "" && state.Playing && !state.Loading && !state.Buffering
}

type IslandCommand struct {
	Action  string  `json:"action"`
	Value   float64 `json:"value"`
	TrackID string  `json:"trackId"`
}

var IslandVisibilityChanged = mygo.NewEvent[bool]("island-visibility-changed")
var IslandAction = mygo.NewEvent[IslandCommand]("island-action")

type IslandWindow struct {
	window           *mygo.Window
	parent           *mygo.Window
	state            IslandState
	shape            islandShape
	grabCursor       islandGrabCursor
	fullscreen       islandFullscreenWatch
	suspended        bool
	requested        bool
	appearance       uint64
	fadeStarted      time.Time
	bufferStarted    time.Time
	spectrum         islandSpectrum
	geometry         islandGeometry
	phase            float32
	target           float32
	keyboardFocus    bool
	efficiencyIdle   bool
	efficiencyFocus  bool
	leaveAt          time.Time
	seeking          bool
	seekValue        float64
	seekTrack        string
	seekPending      bool
	seekUntil        time.Time
	swipeDown        bool
	swipeMoved       bool
	swipeStartX      float32
	swipeStartY      float32
	swipeOffset      float32
	swipeStarted     time.Time
	swipeTrack       string
	volumeUntil      time.Time
	titleMarquee     islandMarquee
	artistMarquee    islandMarquee
	songTransition   islandSongTransition
	songDirection    float32
	songOffset       float32
	songPendingUntil time.Time
	scrollDelta      float64
	errorText        string
	artSource        string
	artCancel        context.CancelFunc
	artGeneration    uint64
	artRetryTimer    *time.Timer
	artRetryAt       time.Time
	artFailures      int
	artInvalid       bool
	artwork          *ui.Bitmap
	artworkStarted   time.Time
	artCache         map[string]islandArtwork
	artAccent        ui.Color
	artAccentFrom    ui.Color
	artAccentStarted time.Time
	artOrder         []string
	displayRectCache islandScreenRect
	hasDisplayRect   bool
}

func (island *IslandWindow) open(parent *mygo.Window) {
	island.parent = parent
	island.requested = true
	island.syncPlaybackVisibility()
}

func (island *IslandWindow) syncPlaybackVisibility() {
	if !island.requested || !island.state.activePlayback() {
		island.display(false)
		return
	}
	if island.window != nil && !island.window.IsDestroyed() {
		island.fullscreen.refresh()
		return
	}
	island.suspended = true
	island.target, island.phase = 0, 0
	island.swipeDown, island.seeking = false, false
	island.keyboardFocus = false
	island.leaveAt = time.Time{}
	island.seekPending = false
	island.swipeOffset = 0
	island.errorText = ""
	island.shape = islandShape{}
	area := mygo.Screen.PrimaryDisplay().Bounds
	width := min(islandSurfaceWidth, area.Width)
	if width <= 0 {
		width = islandSurfaceWidth
	}
	island.geometry = newIslandGeometry(float32(width), 0)
	window := mygo.NewWindow(mygo.WindowOptions{
		Title: "WiseWave Island", X: area.X + (area.Width-width)/2, Y: area.Y,
		Width: width, Height: 232, UseContentSize: true, Frameless: true,
		Transparent: true, BackgroundColor: "#00000000", AlwaysOnTop: true,
		SkipTaskbar: true, DisableResize: true, DisableMove: true,
		DisableMaximize: true, DisableMinimize: true, DisableShadow: true,
		Hidden: true, Content: ui.View(island.view),
	})
	island.window = window
	island.efficiencyFocus = false
	island.efficiencyIdle = false
	window.OnFocus(func() { island.efficiencyFocus = true; island.setEfficiencyIdle(false) })
	window.OnBlur(func() {
		island.efficiencyFocus = false
		if !window.IsDestroyed() {
			window.Invalidate()
		}
	})
	island.grabCursor.attach(island)
	width = island.centerOnMonitor(window)
	island.geometry = newIslandGeometry(float32(width), 0)
	island.shape.apply(window, island.geometry)
	window.OnClosed(func() {
		if island.window != window {
			return
		}
		island.fullscreen.stop()
		island.grabCursor.destroy()
		island.window = nil
		island.cancelArtwork()
		island.visibility(false)
	})
	island.fullscreen.start(island)
}

func (island *IslandWindow) visibility(open bool) {
	if island.parent != nil && !island.parent.IsDestroyed() {
		if err := IslandVisibilityChanged.Emit(island.parent, open); err != nil {
			log.Printf("island visibility: %v", err)
		}
	}
}

func (island *IslandWindow) IsOpen() bool {
	open := false
	mygo.RunOnMain(func() { open = island.window != nil && !island.window.IsDestroyed() && island.window.IsVisible() })
	return open
}

func (island *IslandWindow) setEfficiencyIdle(idle bool) {
	if island.window == nil || island.efficiencyIdle == idle {
		return
	}
	island.efficiencyIdle = idle
	efficiency.IslandIdle(island.window.ID(), idle)
}

func (island *IslandWindow) display(visible bool) {
	visible = visible && island.requested && island.state.activePlayback()
	window := island.window
	if window == nil || window.IsDestroyed() {
		return
	}
	island.suspended = !visible
	if window.IsVisible() == visible {
		return
	}
	island.setEfficiencyIdle(false)
	if visible {
		efficiency.Interact()
		island.spectrum = islandSpectrum{}
		island.songTransition = islandSongTransition{}
		island.songPendingUntil = time.Time{}
		island.songOffset, island.swipeOffset = 0, 0
		island.appearance++
		island.fadeStarted = time.Time{}
		island.phase, island.target = 0, 0
		width := island.centerOnMonitor(window)
		island.geometry = newIslandGeometry(float32(width), 0)
		island.shape.apply(window, island.geometry)
		island.loadArtwork()
		window.ShowInactive()
		island.centerOnMonitor(window)
		window.SetAlwaysOnTop(true)
		window.Invalidate()
	} else {
		island.songTransition = islandSongTransition{}
		island.songPendingUntil = time.Time{}
		island.swipeDown = false
		island.swipeOffset = 0
		island.keyboardFocus = false
		island.target = 0
		island.seeking, island.seekPending = false, false
		island.cancelArtwork()
		window.Hide()
	}
	island.visibility(visible)
}

func (island *IslandWindow) Update(state IslandState) {
	if !islandFinite(state.Position) || !islandFinite(state.Duration) || !islandFinite(state.Volume) {
		return
	}
	state.Duration = max(0, state.Duration)
	state.Position = max(0, min(state.Position, state.Duration))
	state.Volume = max(0, min(100, state.Volume))
	mygo.RunOnMain(func() {
		previous := island.state
		sameTrack := previous.Track == nil && state.Track == nil || previous.Track != nil && state.Track != nil && *previous.Track == *state.Track
		left, right := previous, state
		left.Track, right.Track = nil, nil
		if sameTrack && left == right {
			return
		}
		if previous.Track != nil && state.Track != nil && previous.Track.ID != state.Track.ID && !island.suspended {
			if island.songTransition.started.IsZero() {
				island.songTransition = islandSongTransition{track: *previous.Track, artwork: island.artwork, incoming: *state.Track, started: time.Now(), offset: island.songOffset, direction: island.songDirection}
				if island.songTransition.direction == 0 {
					island.songTransition.direction = -1
				}
				island.songDirection = 0
			} else if previous.Track.ID == island.songTransition.incoming.ID {
				island.songTransition.incomingArtwork = island.artwork
			}
			island.swipeOffset = 0
			island.songPendingUntil = time.Time{}
		}
		island.state = state
		if previous.activePlayback() != state.activePlayback() {
			island.syncPlaybackVisibility()
		}
		if island.trackID() != island.seekTrack {
			island.seekPending = false
		}
		if island.seekPending && math.Abs(state.Position-island.seekValue) < 1.25 {
			island.seekPending = false
		}
		headerChanged := !sameTrack || left.Playing != right.Playing || left.Loading != right.Loading || left.Buffering != right.Buffering || left.ReducedMotion != right.ReducedMotion
		controlsChanged := left.Volume != right.Volume || left.Muted != right.Muted || left.HasPrevious != right.HasPrevious || left.HasNext != right.HasNext || left.RepeatMode != right.RepeatMode || left.Liked != right.Liked
		expanded := island.phase > .08 || island.target > 0
		if island.window != nil && !island.window.IsDestroyed() && !island.suspended {
			island.loadArtwork()
			if headerChanged || expanded && (controlsChanged || left.Position != right.Position || left.Duration != right.Duration) {
				island.setEfficiencyIdle(false)
				island.window.Invalidate()
			}
		}
	})
}

func (island *IslandWindow) Close() { mygo.RunOnMain(island.close) }

func (island *IslandWindow) close() {
	island.requested = false
	if island.window != nil && !island.window.IsDestroyed() {
		island.window.Close()
	}
}

func (island *IslandWindow) trackID() string {
	if island.state.Track == nil {
		return ""
	}
	return island.state.Track.ID
}

func (island *IslandWindow) command(action string, value float64) {
	if island.suspended || island.parent == nil || island.parent.IsDestroyed() || !islandFinite(value) {
		return
	}
	island.errorText = ""
	if action == "next" || action == "previous" {
		island.songDirection = -1
		if action == "previous" {
			island.songDirection = 1
		}
		island.songPendingUntil = time.Now().Add(1500 * time.Millisecond)
	}
	if err := IslandAction.Emit(island.parent, IslandCommand{Action: action, Value: value, TrackID: island.trackID()}); err != nil {
		island.songPendingUntil = time.Time{}
		island.swipeOffset = 0
		island.songDirection = 0
		island.errorText = "couldn't control playback"
	}
}

func (island *IslandWindow) commitSeek() {
	if island.seekTrack == "" || island.seekTrack != island.trackID() {
		island.seekPending = false
		return
	}
	island.seekValue = max(0, min(island.seekValue, island.state.Duration))
	island.seekPending = true
	island.seekUntil = time.Now().Add(2 * time.Second)
	island.command("seek", island.seekValue)
}

func islandFinite(value float64) bool { return !math.IsNaN(value) && !math.IsInf(value, 0) }

func (island *IslandWindow) restoreMain() {
	efficiency.Interact()
	parent := island.parent
	island.close()
	if parent != nil && !parent.IsDestroyed() {
		if parent.IsMinimized() {
			parent.Restore()
		}
		parent.Show()
		parent.Focus()
	}
}

package windows

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type islandArtwork struct {
	bitmap *ui.Bitmap
	accent ui.Color
}

var defaultIslandAccent = ui.RGB(195, 200, 210)
var islandBrandAccent = ui.RGB(241, 131, 161)

const islandAccentBlendDuration = 220 * time.Millisecond

func rgbToHSL(r, g, b float64) (float64, float64, float64) {
	rn, gn, bn := r/255, g/255, b/255
	hi := max(rn, gn, bn)
	lo := min(rn, gn, bn)
	l := (hi + lo) * 0.5
	d := hi - lo
	if d == 0 {
		return 0, 0, l
	}
	var s float64
	if l > 0.5 {
		s = d / (2 - hi - lo)
	} else {
		s = d / (hi + lo)
	}
	var h float64
	switch hi {
	case rn:
		h = (gn - bn) / d
		if gn < bn {
			h += 6
		}
	case gn:
		h = (bn-rn)/d + 2
	default:
		h = (rn-gn)/d + 4
	}
	return h * 60, s, l
}

func hueToChannel(p, q, t float64) float64 {
	if t < 0 {
		t += 1
	}
	if t > 1 {
		t -= 1
	}
	if t < 1.0/6.0 {
		return p + (q-p)*6*t
	}
	if t < 0.5 {
		return q
	}
	if t < 2.0/3.0 {
		return p + (q-p)*(2.0/3.0-t)*6
	}
	return p
}

func hslToRGB(h, s, l float64) (float64, float64, float64) {
	if s <= 0 {
		v := l * 255
		return v, v, v
	}
	var q float64
	if l < 0.5 {
		q = l * (1 + s)
	} else {
		q = l + s - l*s
	}
	p := 2*l - q
	hk := h / 360
	return hueToChannel(p, q, hk+1.0/3.0) * 255,
		hueToChannel(p, q, hk) * 255,
		hueToChannel(p, q, hk-1.0/3.0) * 255
}

func polishIslandAccent(r, g, b float64, colorful bool) ui.Color {
	h, s, l := rgbToHSL(r, g, b)
	if colorful {
		s = max(.60, s)
	}
	for {
		red, green, blue := hslToRGB(h, s, l)
		accent := ui.RGB(uint8(math.Round(clampColor(red))), uint8(math.Round(clampColor(green))), uint8(math.Round(clampColor(blue))))
		if islandAccentLuminance(accent) >= .20 || l >= .80 {
			return accent
		}
		l = min(.80, l+.025)
	}
}

func clampColor(v float64) float64 {
	return min(255, max(0, v))
}

func islandAccentLuminance(accent ui.Color) float64 {
	linear := func(channel uint8) float64 {
		value := float64(channel) / 255 * float64(accent.A) / 255
		if value <= 0.04045 {
			return value / 12.92
		}
		return math.Pow((value+0.055)/1.055, 2.4)
	}
	return 0.2126*linear(accent.R) + 0.7152*linear(accent.G) + 0.0722*linear(accent.B)
}

func visibleIslandAccent(accent ui.Color) ui.Color {
	if islandAccentLuminance(accent) < 0.05 {
		return islandBrandAccent
	}
	return accent
}

func (island *IslandWindow) spectrumColorAt(now time.Time, reduced bool) ui.Color {
	target := island.artAccent
	if target.A == 0 {
		target = defaultIslandAccent
	}
	target = visibleIslandAccent(target)
	if reduced || island.artAccentStarted.IsZero() {
		return target
	}
	progress := min(float64(1), max(float64(0), float64(now.Sub(island.artAccentStarted))/float64(islandAccentBlendDuration)))
	if progress == 1 {
		return target
	}
	blend := progress * progress * (3 - 2*progress)
	from := island.artAccentFrom
	if from.A == 0 {
		from = defaultIslandAccent
	}
	from = visibleIslandAccent(from)
	fromH, fromS, fromL := rgbToHSL(float64(from.R), float64(from.G), float64(from.B))
	toH, toS, toL := rgbToHSL(float64(target.R), float64(target.G), float64(target.B))
	if fromS < 0.14 {
		fromH = toH
	} else if toS < 0.14 {
		toH = fromH
	}
	hueDelta := math.Mod(toH-fromH+540, 360) - 180
	r, g, b := hslToRGB(math.Mod(fromH+hueDelta*blend+360, 360), fromS+(toS-fromS)*blend, fromL+(toL-fromL)*blend)
	return ui.RGB(uint8(math.Round(clampColor(r))), uint8(math.Round(clampColor(g))), uint8(math.Round(clampColor(b))))
}

func (island *IslandWindow) setArtwork(art islandArtwork) {
	island.setEfficiencyIdle(false)
	now := time.Now()
	island.artwork = art.bitmap
	island.artAccentFrom = island.spectrumColorAt(now, island.state.ReducedMotion)
	island.artAccent = art.accent
	island.artAccentStarted = now
	island.artworkStarted = now
}

func (island *IslandWindow) clearArtworkAccent() {
	now := time.Now()
	island.artAccentFrom = island.spectrumColorAt(now, island.state.ReducedMotion)
	island.artAccent = defaultIslandAccent
	island.artAccentStarted = now
	island.artworkStarted = now
}

func decodeIslandArtwork(data []byte) (image.Image, error) {
	config, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || config.Width < 1 || config.Height < 1 || config.Width > 2048 || config.Height > 2048 {
		return nil, errors.New("invalid island artwork")
	}
	source, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	bounds := source.Bounds()
	edge := min(bounds.Dx(), bounds.Dy())
	left, top := bounds.Min.X+(bounds.Dx()-edge)/2, bounds.Min.Y+(bounds.Dy()-edge)/2
	thumbnail := image.NewRGBA(image.Rect(0, 0, 112, 112))
	for y := 0; y < 112; y++ {
		for x := 0; x < 112; x++ {
			pixel := color.RGBAModel.Convert(source.At(left+x*edge/112, top+y*edge/112)).(color.RGBA)
			thumbnail.SetRGBA(x, y, pixel)
		}
	}
	return thumbnail, nil
}

func islandArtworkURL(raw string) bool {
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Scheme != "https" || parsed.User != nil || parsed.Port() != "" {
		return false
	}
	host := strings.ToLower(parsed.Hostname())
	for _, domain := range []string{"ytimg.com", "googleusercontent.com", "ggpht.com", "scdn.co", "saavncdn.com"} {
		if host == domain || strings.HasSuffix(host, "."+domain) {
			return true
		}
	}
	return false
}

func (island *IslandWindow) loadArtwork() {
	if island.suspended || island.window == nil || island.window.IsDestroyed() {
		return
	}
	source := ""
	if island.state.Track != nil {
		source = island.state.Track.AlbumArtURL
	}
	if source == island.artSource {
		if island.artwork != nil || island.artCancel != nil || island.artInvalid {
			return
		}
		if time.Now().Before(island.artRetryAt) {
			island.scheduleArtworkRetry()
			return
		}
	} else {
		island.cancelArtwork()
		island.artSource, island.artwork = source, nil
		island.artRetryAt = time.Time{}
		island.artFailures, island.artInvalid = 0, false
	}
	if cached, ok := island.artCache[source]; ok {
		island.setArtwork(cached)
		return
	}
	if !islandArtworkURL(source) {
		island.artInvalid = true
		island.clearArtworkAccent()
		return
	}
	island.cancelArtwork()
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	island.artCancel = cancel
	generation := island.artGeneration
	window := island.window
	go func() {
		decoded, err := fetchIslandArtwork(ctx, source)
		accent := defaultIslandAccent
		if err == nil {
			accent = islandArtworkAccent(decoded)
			err = ctx.Err()
		}
		cancel()
		mygo.RunOnMain(func() {
			if island.window != window || window.IsDestroyed() || island.suspended || island.artSource != source || island.artGeneration != generation {
				return
			}
			island.artCancel = nil
			if err != nil {
				island.artFailures++
				if island.artFailures >= 5 || errors.Is(err, errInvalidIslandArtwork) {
					island.artInvalid = true
					island.artRetryAt = time.Time{}
					island.clearArtworkAccent()
					window.Invalidate()
					return
				}
				delay := min(30*time.Second, 2*time.Second<<uint(island.artFailures-1))
				island.artRetryAt = time.Now().Add(delay)
				island.clearArtworkAccent()
				island.scheduleArtworkRetry()
				window.Invalidate()
				return
			}
			island.artFailures = 0
			island.artRetryAt = time.Time{}
			bitmap := ui.NewBitmap(decoded)
			art := islandArtwork{bitmap: bitmap, accent: accent}
			island.setArtwork(art)
			if island.artCache == nil {
				island.artCache = make(map[string]islandArtwork)
			}
			if len(island.artOrder) >= 8 {
				delete(island.artCache, island.artOrder[0])
				island.artOrder = island.artOrder[1:]
			}
			island.artCache[source] = art
			island.artOrder = append(island.artOrder, source)
			window.Invalidate()
		})
	}()
}

func (island *IslandWindow) cancelArtwork() {
	island.artGeneration++
	if island.artCancel != nil {
		island.artCancel()
		island.artCancel = nil
	}
	if island.artRetryTimer != nil {
		island.artRetryTimer.Stop()
		island.artRetryTimer = nil
	}
}

func (island *IslandWindow) scheduleArtworkRetry() {
	if island.suspended || island.window == nil || island.window.IsDestroyed() || island.artRetryTimer != nil {
		return
	}
	window, source, generation := island.window, island.artSource, island.artGeneration
	delay := max(time.Millisecond, time.Until(island.artRetryAt))
	island.artRetryTimer = time.AfterFunc(delay, func() {
		window.Update(func() {
			if island.window != window || window.IsDestroyed() || island.suspended || island.artSource != source || island.artGeneration != generation {
				return
			}
			island.artRetryTimer = nil
			island.loadArtwork()
		})
	})
}

var errInvalidIslandArtwork = errors.New("unusable island artwork")

func fetchIslandArtwork(ctx context.Context, source string) (image.Image, error) {
	client := &http.Client{Timeout: 6 * time.Second, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !islandArtworkURL(request.URL.String()) {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return nil, err
	}
	response, err := client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		if response.StatusCode < 500 && response.StatusCode != http.StatusRequestTimeout && response.StatusCode != http.StatusTooManyRequests {
			return nil, errInvalidIslandArtwork
		}
		return nil, errors.New("artwork response failed")
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 3<<20))
	if err != nil {
		return nil, err
	}
	if len(data) == 3<<20 {
		return nil, errInvalidIslandArtwork
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	decoded, err := decodeIslandArtwork(data)
	if err != nil {
		return nil, errInvalidIslandArtwork
	}
	return decoded, nil
}

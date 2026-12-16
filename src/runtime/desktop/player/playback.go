package player

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/fgn/puropus"
	"wisewave-runtime/desktop/efficiency"
	"wisewave-runtime/desktop/reports"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/models"
)

type Playback struct {
	music               *Music
	reports             *reports.Recorder
	song                CachedSong
	audioCache          *audioCache
	prefetchID          string
	prefetchVersion     uint64
	prefetchCancel      context.CancelFunc
	mu                  sync.Mutex
	player              *audio.Player
	decoder             audio.Decoder
	streamBuf           *streamBuffer
	outputLatency       audioOutputLatency
	outputErrorReported bool
	version             uint64
	endVersion          uint64
	endWatch            func()
	endDecoder          *playbackDecoder
	ended               bool
	cancel              context.CancelFunc
	err                 string
	volume              float64
	currentID           string
	bitrate             int
	codec               string
	duration            time.Duration
	loudness            float64
	equalizer           atomic.Pointer[eqSettings]
	maxBitrate          atomic.Int32
	normalize           bool
}

type PlaybackState struct {
	TrackID     string  `json:"track_id"`
	Duration    float64 `json:"duration"`
	Playing     bool    `json:"playing"`
	Ended       bool    `json:"ended"`
	Position    float64 `json:"position"`
	Error       string  `json:"error"`
	Bitrate     int     `json:"bitrate"`
	Codec       string  `json:"codec"`
	SampleRate  int     `json:"sample_rate"`
	Channels    int     `json:"channels"`
	BufferAhead float64 `json:"buffer_ahead"`
	Buffering   bool    `json:"buffering"`
	LatencyMs   int     `json:"latency_ms"`
	LoudnessDb  float64 `json:"loudness_db"`
}

var PlaybackEnded = mygo.NewEvent[string]("playback-ended")

const normalStreamingBitrate = 96000
const highStreamingBitrate = 320000
const maxOpusSourceBytes = 64 << 20

var errOpusPlaybackLimit = errors.New("Opus source exceeds playback limit")

type playbackDecoder struct {
	audio.Decoder
	failed atomic.Bool
}

func (d *playbackDecoder) Read(samples []float32) (int, error) {
	n, err := d.Decoder.Read(samples)
	if (err != nil && !errors.Is(err, io.EOF)) || (n == 0 && err == nil) {
		d.failed.Store(true)
	}
	return n, err
}

func (d *playbackDecoder) SetPosition(frame int64) error {
	err := d.Decoder.SetPosition(frame)
	d.failed.Store(err != nil && !errors.Is(err, io.EOF))
	return err
}

func NewPlayback(music *Music, recorder *reports.Recorder) *Playback {
	cache, err := newAudioCache()
	if err != nil {
		log.Printf("audio cache unavailable: %v", err)
	}
	p := &Playback{music: music, reports: recorder, audioCache: cache, volume: 1.0, normalize: false}
	p.maxBitrate.Store(highStreamingBitrate)
	return p
}

func trackCacheDetails(track models.Track) CachedSong {
	return CachedSong{ID: track.ID, Title: track.Title, Artist: track.Artist, Artwork: track.AlbumArtURL}
}

func (p *Playback) Play(id string) error { return p.load(models.Track{ID: id}, 0, true) }
func (p *Playback) PlayTrack(track models.Track) error {
	return p.PlayTrackAt(track, 0)
}

func (p *Playback) PlayTrackAt(track models.Track, position float64) error {
	if math.IsNaN(position) || math.IsInf(position, 0) {
		return errors.New("Invalid playback position")
	}
	if track.DurationSeconds > 0 && position >= float64(track.DurationSeconds) {
		position = 0
	}
	return p.load(track, max(0, min(position, 86400)), true)
}

func (p *Playback) Prepare(id string, position float64) error {
	return p.PrepareTrack(models.Track{ID: id}, position)
}

func (p *Playback) PrepareTrack(track models.Track, position float64) error {
	if math.IsNaN(position) || math.IsInf(position, 0) {
		return errors.New("Invalid playback position")
	}
	return p.load(track, max(0, min(position, 86400)), false)
}
func (p *Playback) load(track models.Track, position float64, start bool) (loadErr error) {
	id := track.ID
	if !validTrackID(id) {
		return errors.New("Invalid track")
	}
	p.mu.Lock()
	p.releaseTrackLocked()
	efficiency.AudioActive(true)
	p.currentID = id
	song := trackCacheDetails(track)
	p.song = song
	version := p.version
	limit := int(p.maxBitrate.Load())
	p.mu.Unlock()

	defer func() {
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.version == version {
			efficiency.AudioActive(p.player != nil && p.player.Playing())
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	keep := false
	defer func() {
		if !keep {
			cancel()
		}
	}()
	defer func() {
		var failure *audioLoadFailure
		if loadErr != nil && ctx.Err() == nil && errors.As(loadErr, &failure) {
			p.mu.Lock()
			current := p.version == version
			p.mu.Unlock()
			if current {
				p.reportAudio(song, failure.code, failure.message, failure.cause, reports.Playback{
					PositionSeconds: position, DurationSeconds: failure.duration.Seconds(), Codec: failure.codec, Bitrate: failure.bitrate,
				})
			}
		}
	}()
	p.mu.Lock()
	if version != p.version {
		p.mu.Unlock()
		cancel()
		return nil
	}
	p.cancel = cancel
	p.mu.Unlock()

	var sb *streamBuffer
	var decoder audio.Decoder
	var bitrate int
	var duration time.Duration
	var loudness float64
	var cached *opusDecoder
	var localErr error
	decoder, sb, duration, localErr = p.downloadedAudio(id)
	if localErr != nil {
		return &audioLoadFailure{code: "saved_audio_decode_failed", message: "Saved audio could not be decoded; download this song again", cause: audioCause(localErr)}
	}
	local := decoder != nil
	if !local && videoID.MatchString(id) {
		cached = p.cachedPlaybackAudio(id, limit)
	}
	if local {
		if duration <= 0 && decoder.Len() > 0 && decoder.SampleRate() > 0 {
			duration = time.Duration(decoder.Len()) * time.Second / time.Duration(decoder.SampleRate())
		}
		if sb != nil && duration > 0 {
			bitrate = int(float64(sb.contentLength*8) / duration.Seconds())
		}
	}
	if !local {
		startup, stopStartup := context.WithTimeout(ctx, 25*time.Second)
		defer stopStartup()
		var upgrade *innertube.ResolvedAudioStream
		if cached != nil && limit == highStreamingBitrate && cached.sb.bitrate <= normalStreamingBitrate {
			upgradeCtx, stopUpgrade := context.WithTimeout(startup, 2*time.Second)
			stream, err := p.resolveStream(upgradeCtx, id, limit)
			stopUpgrade()
			if err == nil && stream.Bitrate > cached.sb.bitrate {
				upgrade = stream
			}
		}
		if cached == nil || upgrade != nil {
			onlineDecoder, onlineBuffer, stream, stopOnline, err := p.tryOnlineAudio(ctx, startup, id, limit, song, upgrade, true)
			var failure *audioLoadFailure
			if cached == nil && errors.As(err, &failure) && videoID.MatchString(id) && startup.Err() == nil {
				p.music.streams.Invalidate(playbackStreamKey(id, limit))
				for _, options := range playbackAlternatives(limit, failure.codec) {
					if startup.Err() != nil {
						break
					}
					alternate, resolveErr := p.music.client.ResolveAudio(startup, id, options)
					if resolveErr != nil {
						if startup.Err() == nil {
							log.Printf("resolve fallback audio for %s: %s", id, audioFailureDiagnostic(resolveErr))
						}
						continue
					}
					var alternateErr error
					onlineDecoder, onlineBuffer, stream, stopOnline, alternateErr = p.tryOnlineAudio(ctx, startup, id, limit, song, alternate, false)
					if alternateErr == nil {
						err = nil
						p.music.streams.Put(playbackStreamKey(id, limit), *stream)
						break
					}
				}
				for _, provider := range []string{"saavn", "gaana"} {
					if err == nil || startup.Err() != nil {
						break
					}
					match := p.music.matchAlternateProvider(startup, track, provider)
					if match == nil {
						continue
					}
					var matchErr error
					onlineDecoder, onlineBuffer, stream, stopOnline, matchErr = p.tryOnlineAudio(ctx, startup, match.ID, limit, trackCacheDetails(*match), nil, false)
					if matchErr == nil {
						err = nil
					}
				}
			}
			switch {
			case err != nil:
				stopOnline()
				if cached == nil {
					return err
				}
			case cached != nil && stream.Bitrate <= cached.sb.bitrate:
				stopOnline()
				if closer, ok := onlineDecoder.(interface{ Close() error }); ok {
					_ = closer.Close()
				}
			default:
				if cached != nil {
					_ = cached.Close()
					cached = nil
				}
				decoder, sb = onlineDecoder, onlineBuffer
				bitrate = stream.Bitrate
				duration = time.Duration(stream.DurationMs) * time.Millisecond
				if aac, ok := decoder.(*aacDecoder); ok && duration <= 0 && aac.packed != nil {
					duration = aac.packed.duration
				}
				loudness = stream.LoudnessDB
			}
		}
		if cached != nil {
			p.audioCache.rememberDetails(id, song)
			decoder, sb = cached, cached.sb
			bitrate, duration = sb.bitrate, sb.duration
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	if version != p.version {
		if closer, ok := decoder.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
		if sb != nil {
			sb.Close()
		}
		return nil
	}
	if duration <= 0 && decoder.Len() > 0 && decoder.SampleRate() > 0 {
		duration = time.Duration(decoder.Len()) * time.Second / time.Duration(decoder.SampleRate())
	}

	if opus, ok := decoder.(*opusDecoder); ok {
		opus.eq.source = &p.equalizer
	} else if aac, ok := decoder.(*aacDecoder); ok {
		aac.eq.source = &p.equalizer
	}
	p.endDecoder = &playbackDecoder{Decoder: decoder}
	player := audio.NewPlayer(p.endDecoder)
	p.loudness = loudness
	targetGain := innertube.CalculateLoudnessGain(p.loudness, p.normalize)
	player.SetVolume(p.volume * targetGain)
	p.player = player
	p.decoder = decoder
	p.streamBuf = sb
	p.bitrate = bitrate
	p.codec = streamCodecName(decoder)
	p.duration = duration
	if position > 0 {
		player.Seek(time.Duration(position * float64(time.Second)))
	}
	if start {
		p.watchEnd()
		player.Play()
	}

	if err := audio.Err(); start && err != nil {
		p.clearEndWatch()
		player.Close()
		p.player = nil
		p.decoder = nil
		p.streamBuf = nil
		if closer, ok := decoder.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
		if sb != nil {
			sb.Close()
		}
		return &audioLoadFailure{code: "output_unavailable", message: "Audio output is unavailable", cause: "audio_output"}
	}
	keep = true

	if loudness == 0 && videoID.MatchString(id) {
		go func() {
			lCtx, lCancel := context.WithTimeout(ctx, 5*time.Second)
			defer lCancel()
			if l, err := p.music.client.Loudness(lCtx, id); err == nil && l.LoudnessDB != 0 {
				p.mu.Lock()
				if p.version == version && p.player != nil {
					p.loudness = l.LoudnessDB
					gain := innertube.CalculateLoudnessGain(p.loudness, p.normalize)
					p.player.SetVolume(p.volume * gain)
				}
				p.mu.Unlock()
			}
		}()
	}

	return nil
}

func (p *Playback) tryOnlineAudio(ctx, startup context.Context, id string, limit int, song CachedSong, stream *innertube.ResolvedAudioStream, allowRefresh bool) (audio.Decoder, *streamBuffer, *innertube.ResolvedAudioStream, context.CancelFunc, error) {
	attempt, cancel := context.WithCancel(ctx)
	timedOut := make(chan struct{})
	attemptLimit, stopLimit := context.WithTimeout(startup, 12*time.Second)
	defer stopLimit()
	stopTimeout := context.AfterFunc(attemptLimit, func() {
		cancel()
		close(timedOut)
	})
	decoder, buffer, resolved, err := p.openOnlineAudio(attempt, cancel, id, limit, song, stream, allowRefresh)
	timedOutAlready := !stopTimeout()
	if timedOutAlready || attemptLimit.Err() != nil {
		if timedOutAlready {
			<-timedOut
		}
		cancel()
		if closer, ok := decoder.(interface{ Close() error }); ok {
			_ = closer.Close()
		}
		failure := &audioLoadFailure{code: "load_failed", message: "Audio could not be loaded", cause: "request_timeout"}
		var previous *audioLoadFailure
		if errors.As(err, &previous) {
			failure.codec, failure.bitrate, failure.duration = previous.codec, previous.bitrate, previous.duration
		}
		return nil, nil, nil, cancel, failure
	}
	if err != nil {
		cancel()
	}
	return decoder, buffer, resolved, cancel, err
}

func readWholeAudio(response *http.Response, limit int64) ([]byte, error) {
	reader := io.LimitReader(innertube.WrapIfSABR(response), limit)
	length := response.ContentLength
	if length <= 0 || length > min(limit, 16<<20) || isUMPResponse(response) {
		return io.ReadAll(reader)
	}
	buffer := bytes.NewBuffer(make([]byte, 0, int(length)+bytes.MinRead))
	_, err := buffer.ReadFrom(reader)
	return buffer.Bytes(), err
}

func (p *Playback) openOnlineAudio(ctx context.Context, cancel context.CancelFunc, id string, limit int, song CachedSong, stream *innertube.ResolvedAudioStream, allowRefresh bool) (audio.Decoder, *streamBuffer, *innertube.ResolvedAudioStream, error) {
	generation := cacheGeneration.Load()
	streamKey := playbackStreamKey(id, limit)
	var err error
	if stream == nil {
		stream, err = p.resolveStream(ctx, id, limit)
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("resolve audio for %s: %s", id, audioFailureDiagnostic(err))
		}
		return nil, nil, nil, &audioLoadFailure{code: "resolve_failed", message: "Audio is unavailable for this track", cause: audioCause(err)}
	}

	isHLS := stream.IsHLS || strings.Contains(strings.ToLower(stream.MimeType), "mpegurl")
	streamFailure := func(code, message, cause string) *audioLoadFailure {
		return &audioLoadFailure{code: code, message: message, cause: cause,
			codec: audioReportCodec(stream.Codec, stream.MimeType, isHLS), bitrate: stream.Bitrate, duration: time.Duration(stream.DurationMs) * time.Millisecond}
	}
	var response *http.Response
	if !isHLS {
		response, err = openResolvedAudio(ctx, p.music.http, stream, generation)
	}
	if !isHLS && (err != nil || (response != nil && response.StatusCode != http.StatusOK)) {
		if response != nil {
			_ = response.Body.Close()
		}
		if !allowRefresh {
			return nil, nil, nil, streamFailure("load_failed", "Audio could not be loaded", audioResponseCause(response, err))
		}
		p.music.streams.Invalidate(streamKey)
		resolved, resErr := p.resolveStream(ctx, id, limit)
		if resErr != nil {
			return nil, nil, nil, streamFailure("load_failed", "Audio could not be loaded", audioCause(resErr))
		}
		stream = resolved
		isHLS = stream.IsHLS || strings.Contains(strings.ToLower(stream.MimeType), "mpegurl")
		if !isHLS {
			response, err = openResolvedAudio(ctx, p.music.http, stream, generation)
			if err != nil || (response != nil && response.StatusCode != http.StatusOK) {
				p.music.streams.Invalidate(streamKey)
				if response != nil {
					_ = response.Body.Close()
				}
				return nil, nil, nil, streamFailure("load_failed", "Audio could not be loaded", audioResponseCause(response, err))
			}
		}
	}

	var decoder audio.Decoder
	var sb *streamBuffer
	if isHLS {
		decoder, err = newHLSAACDecoder(ctx, stream.URL, stream.UserAgent)
	} else if strings.Contains(strings.ToLower(stream.MimeType), "mp4") || strings.Contains(strings.ToLower(stream.MimeType), "aac") || stream.Codec == "AAC" {
		data, readErr := readWholeAudio(response, maxAACSourceBytes+1)
		_ = response.Body.Close()
		if readErr != nil {
			if ctx.Err() == nil {
				log.Printf("read audio for %s: %s", id, audioFailureDiagnostic(readErr))
			}
			return nil, nil, nil, streamFailure("load_failed", "Audio could not be loaded", audioCause(readErr))
		} else if len(data) > maxAACSourceBytes {
			err = errors.New("AAC source exceeds playback limit")
		} else {
			decoder, err = newM4AAACDecoder(data)
		}
	} else {
		bitrate := stream.Bitrate
		duration := time.Duration(stream.DurationMs) * time.Millisecond
		sb = newStreamBuffer(innertube.WrapIfSABR(response), cancel, response.ContentLength, bitrate, duration, func(data []byte) { p.storeAudio(id, data, bitrate, duration, song, generation) })
		decoder, err = newOpus(sb)
	}
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("decode audio for %s (%s): %s", id, stream.MimeType, audioFailureDiagnostic(err))
		}
		if sb != nil {
			sb.Close()
		}
		return nil, nil, nil, streamFailure("decode_failed", "Audio format could not be decoded", audioCause(err))
	}
	return decoder, sb, stream, nil
}

func (p *Playback) clearEndWatch() {
	p.endVersion++
	p.ended = false
	if p.endWatch != nil {
		p.endWatch()
		p.endWatch = nil
	}
}

func (p *Playback) watchEnd() {
	p.clearEndWatch()
	player, decoder, id, version := p.player, p.endDecoder, p.currentID, p.endVersion
	p.endWatch = player.OnEnd(func() {
		p.mu.Lock()
		if p.endVersion != version {
			p.mu.Unlock()
			return
		}
		efficiency.AudioActive(false)
		p.ended = !decoder.failed.Load()
		if !p.ended {
			p.err = "Audio stream ended unexpectedly"
			cause := "decoder_read"
			if p.streamBuf != nil {
				p.streamBuf.mu.Lock()
				if err := p.streamBuf.err; err != nil && !errors.Is(err, io.EOF) {
					cause = audioCause(err)
					if errors.Is(err, errOpusPlaybackLimit) {
						p.err = "This Opus stream is too large to play online"
					}
				}
				p.streamBuf.mu.Unlock()
			}
			p.reportAudio(p.song, "stream_ended_unexpectedly", p.err, cause, reports.Playback{
				PositionSeconds: player.Position().Seconds(), DurationSeconds: p.duration.Seconds(), Codec: p.codec, Bitrate: p.bitrate,
			})
		}
		p.mu.Unlock()
		_ = PlaybackEnded.Broadcast(id)
	})
}

func (p *Playback) Pause() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.player != nil {
		p.clearEndWatch()
		p.player.Pause()
		efficiency.AudioActive(false)
	}
}

func (p *Playback) Resume() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.player != nil {
		efficiency.AudioActive(true)
		p.err = ""
		p.watchEnd()
		p.player.Play()
	}
}

func (p *Playback) Stop() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.releaseTrackLocked()
	efficiency.AudioActive(false)
}

func (p *Playback) releaseTrackLocked() {
	p.version++
	if p.cancel != nil {
		p.cancel()
		p.cancel = nil
	}
	p.clearEndWatch()
	p.endDecoder = nil
	if p.player != nil {
		p.player.Close()
		p.player = nil
	}
	if closer, ok := p.decoder.(interface{ Close() error }); ok {
		_ = closer.Close()
	}
	if p.streamBuf != nil {
		p.streamBuf.Close()
		p.streamBuf = nil
	}
	p.decoder = nil
	p.currentID = ""
	p.song = CachedSong{}
	p.outputErrorReported = false
	p.err = ""
	p.bitrate = 0
	p.codec = ""
	p.duration = 0
	p.loudness = 0
}

func (p *Playback) Reset() error {
	p.mu.Lock()
	id := p.currentID
	pos := 0.0
	if p.player != nil {
		pos = p.player.Position().Seconds()
	}
	p.mu.Unlock()
	if id == "" {
		return nil
	}
	if err := p.Play(id); err != nil {
		return err
	}
	if pos > 0 {
		p.Seek(pos)
	}
	return nil
}

func (p *Playback) Seek(seconds float64) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.player != nil {
		if p.player.Playing() {
			p.watchEnd()
		} else {
			p.clearEndWatch()
		}
		p.err = ""
		p.player.Seek(time.Duration(max(0, min(seconds, 86400)) * float64(time.Second)))
	}
}

func (p *Playback) Volume(value float64) {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.volume = max(0, min(value, 1))
	if p.player != nil {
		targetGain := innertube.CalculateLoudnessGain(p.loudness, p.normalize)
		p.player.SetVolume(p.volume * targetGain)
	}
}

func (p *Playback) SetStreamingQuality(quality string) error {
	limits := map[string]int32{"Normal": normalStreamingBitrate, "High": highStreamingBitrate}
	limit, ok := limits[quality]
	if !ok {
		return errors.New("Unsupported streaming quality")
	}
	p.maxBitrate.Store(limit)
	return nil
}

func (p *Playback) SetEqualizer(preset string) error {
	presets := map[string][]float64{"Flat": {0, 0, 0, 0, 0, 0}, "Bass boost": {4, 3, 1, 0, 0, 0}, "Vocal": {-1, -1, 0, 2, 3, 1}, "Treble boost": {0, 0, 0, 0, 2, 4}, "Acoustic": {2, 1, 0, 0, 1, 2}}
	value, ok := presets[preset]
	if !ok {
		return errors.New("Invalid equalizer preset")
	}
	return p.SetEqualizerBands(true, value)
}

func (p *Playback) SetEqualizerBands(enabled bool, gains []float64) error {
	if len(gains) != 6 {
		return errors.New("Equalizer requires six bands")
	}
	config := &eqSettings{enabled: enabled}
	for i, gain := range gains {
		if math.IsNaN(gain) || math.IsInf(gain, 0) || gain < -12 || gain > 12 {
			return errors.New("Invalid equalizer gain")
		}
		config.gains[i] = gain
	}
	p.equalizer.Store(config)
	return nil
}

func (p *Playback) SetNormalize(enable bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.normalize = enable
	if p.player != nil {
		targetGain := innertube.CalculateLoudnessGain(p.loudness, p.normalize)
		p.player.SetVolume(p.volume * targetGain)
	}
}

func (p *Playback) storeAudio(id string, data []byte, bitrate int, duration time.Duration, song CachedSong, generation uint64) {
	if p.audioCache == nil {
		return
	}
	var err error
	efficiency.RunCacheWork(func() {
		var source puropus.Source
		source, err = puropus.ReadPackets(bytes.NewReader(data))
		if err == nil && duration <= 0 {
			duration = source.Duration()
		}
	})
	if err != nil {
		log.Printf("audio cache validation for %s: %v", id, err)
		return
	}

	if bitrate <= 0 && duration > 0 {
		bitrate = int(float64(len(data)*8) / duration.Seconds())
	}
	if err := p.audioCache.put(id, data, bitrate, duration, song, generation); err != nil {
		log.Printf("write audio cache for %s: %v", id, err)
	}
}

func (p *Playback) cachedPlaybackAudio(id string, limit int) *opusDecoder {
	if p.audioCache == nil {
		return nil
	}
	cached, err := p.audioCache.get(id)
	if err == nil && cached != nil {
		if limit > 0 && cached.bitrate > limit {
			_ = cached.file.Close()
			return nil
		}
		buffer := newStoredStreamBuffer(cached.file, audioCacheHeader, cached.size, cached.bitrate, cached.duration)
		var decoder *opusDecoder
		decoder, err = newOpus(buffer)
		if err == nil {
			return decoder
		}
		_ = buffer.Close()
	}
	if err != nil {
		log.Printf("read audio cache for %s: %v", id, err)
		if removeErr := p.audioCache.remove(id); removeErr != nil {
			log.Printf("remove invalid audio cache for %s: %v", id, removeErr)
		}
	}
	return nil
}

func playbackStreamKey(id string, limit int) string {
	return strconv.Itoa(limit) + "/" + id
}

func (p *Playback) resolveStream(ctx context.Context, id string, limit int) (*innertube.ResolvedAudioStream, error) {
	key := playbackStreamKey(id, limit)
	if stream, ok := p.music.streams.Get(key); ok {
		return stream, nil
	}
	stream, err := p.music.resolveAudio(ctx, id, limit)
	if err == nil {
		p.music.streams.Put(key, *stream)
	}
	return stream, err
}

func (p *Playback) Prefetch(id string) {
	p.prefetch(id, CachedSong{})
}

func (p *Playback) PrefetchTrack(track models.Track) {
	p.prefetch(track.ID, trackCacheDetails(track))
}

func (p *Playback) prefetch(id string, song CachedSong) {
	p.mu.Lock()
	if p.prefetchID == id {
		p.mu.Unlock()
		return
	}
	if p.prefetchCancel != nil {
		p.prefetchCancel()
		p.prefetchCancel = nil
	}
	p.prefetchID = id
	p.prefetchVersion++
	version := p.prefetchVersion
	if !validTrackID(id) {
		p.mu.Unlock()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	limit := int(p.maxBitrate.Load())
	generation := cacheGeneration.Load()
	p.prefetchCancel = cancel
	p.mu.Unlock()
	go func() {
		defer cancel()
		defer func() {
			p.mu.Lock()
			if p.prefetchVersion == version {
				p.prefetchID = ""
				p.prefetchCancel = nil
			}
			p.mu.Unlock()
		}()
		if p.audioCache != nil && videoID.MatchString(id) {
			cached, err := p.audioCache.get(id)
			if err != nil {
				log.Printf("read prefetched audio cache for %s: %v", id, err)
				if removeErr := p.audioCache.remove(id); removeErr != nil {
					log.Printf("remove invalid audio cache for %s: %v", id, removeErr)
				}
			}
			if cached != nil {
				_ = cached.file.Close()
				if cached.bitrate <= limit {
					p.audioCache.rememberDetails(id, song)
					return
				}
			}
		}
		stream, err := p.resolveStream(ctx, id, limit)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("prefetch audio for %s: %v", id, err)
			}
			return
		}
		if p.audioCache == nil || stream.Codec == "AAC" || stream.IsHLS || !videoID.MatchString(id) {
			return
		}
		response, err := openResolvedAudio(ctx, p.music.http, stream, generation)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("prefetch audio for %s: %v", id, err)
			}
			return
		}
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			p.music.streams.Invalidate(playbackStreamKey(id, limit))
			log.Printf("prefetch audio for %s: HTTP %d", id, response.StatusCode)
			return
		}
		data, err := readWholeAudio(response, maxOpusSourceBytes+1)
		if err != nil {
			if ctx.Err() == nil {
				log.Printf("prefetch audio for %s: %v", id, err)
			}
			return
		}
		if ctx.Err() != nil || len(data) > maxOpusSourceBytes {
			return
		}
		p.storeAudio(id, data, stream.Bitrate, time.Duration(stream.DurationMs)*time.Millisecond, song, generation)
	}()
}

func (p *Playback) State() PlaybackState {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.player == nil {
		return PlaybackState{TrackID: p.currentID, Error: p.err, LoudnessDb: p.loudness}
	}
	if audio.Err() != nil {
		position := p.player.Position().Seconds()
		if !p.outputErrorReported {
			p.outputErrorReported = true
			p.reportAudio(p.song, "output_unavailable", "Audio output is unavailable", "audio_output", reports.Playback{
				PositionSeconds: position, DurationSeconds: p.duration.Seconds(), Codec: p.codec, Bitrate: p.bitrate,
			})
		}
		return PlaybackState{TrackID: p.currentID, Position: position, Error: "Audio output is unavailable", LoudnessDb: p.loudness}
	}
	p.outputErrorReported = false
	sampleRate := 0
	channels := 0
	if p.decoder != nil {
		sampleRate = p.decoder.SampleRate()
		channels = p.decoder.Channels()
	}
	pos := p.player.Position().Seconds()
	bufferAhead := 0.0
	duration := 0.0
	if p.streamBuf != nil {
		bufferAhead = p.streamBuf.BufferAhead(pos)
		duration = p.streamBuf.duration.Seconds()
	} else if p.duration > 0 {
		duration = p.duration.Seconds()
	}
	aacBuffering := false
	if decoder, ok := p.decoder.(*aacDecoder); ok {
		if decoder.mp4 != nil {
			bufferAhead = max(0, duration-pos)
		} else {
			bufferAhead = decoder.BufferAhead(p.bitrate)
		}
		aacBuffering = decoder.waiting.Load()
	}
	playing := p.player.Playing()
	latencyMs := 0
	if playing {
		latencyMs = p.outputLatency.milliseconds()
	}
	return PlaybackState{
		TrackID:     p.currentID,
		Duration:    duration,
		Playing:     playing,
		Ended:       p.ended,
		Position:    pos,
		Error:       p.err,
		Bitrate:     p.bitrate,
		Codec:       p.codec,
		SampleRate:  sampleRate,
		Channels:    channels,
		BufferAhead: bufferAhead,
		Buffering:   playing && ((p.streamBuf != nil && p.streamBuf.waiting.Load() > 0) || aacBuffering),
		LatencyMs:   latencyMs,
		LoudnessDb:  p.loudness,
	}
}

type streamBuffer struct {
	mu            sync.Mutex
	cond          *sync.Cond
	data          []byte
	err           error
	done          bool
	stored        *io.SectionReader
	closeSource   func() error
	cancel        context.CancelFunc
	contentLength int64
	bitrate       int
	duration      time.Duration
	waiting       atomic.Int32
	onComplete    func([]byte)
}

func newStreamBuffer(source io.ReadCloser, cancel context.CancelFunc, contentLength int64, bitrate int, duration time.Duration, onComplete func([]byte)) *streamBuffer {
	sb := &streamBuffer{
		closeSource:   sync.OnceValue(source.Close),
		cancel:        cancel,
		contentLength: contentLength,
		bitrate:       bitrate,
		duration:      duration,
		onComplete:    onComplete,
	}
	sb.cond = sync.NewCond(&sb.mu)
	go sb.fetch(source, maxOpusSourceBytes)
	return sb
}

func newStoredStreamBuffer(file *os.File, offset, size int64, bitrate int, duration time.Duration) *streamBuffer {
	return &streamBuffer{
		stored:        io.NewSectionReader(file, offset, size),
		closeSource:   sync.OnceValue(file.Close),
		contentLength: size,
		bitrate:       bitrate,
		duration:      duration,
		done:          true,
		err:           io.EOF,
	}
}

func (sb *streamBuffer) fetch(source io.ReadCloser, limit int) {
	defer sb.closeSource()
	buf := make([]byte, 32*1024)
	remaining := limit
	for {
		// Read one extra byte to distinguish an oversized stream from EOF at the limit.
		n, err := source.Read(buf[:min(len(buf), remaining+1)])
		if n > remaining {
			n, err = remaining, errOpusPlaybackLimit
		}
		sb.mu.Lock()
		if n > 0 {
			if needed := len(sb.data) + n; needed > cap(sb.data) {
				data := make([]byte, len(sb.data), min(limit, max(needed, 2*cap(sb.data))))
				copy(data, sb.data)
				sb.data = data
			}
			sb.data = append(sb.data, buf[:n]...)
			remaining -= n
			sb.cond.Broadcast()
		}
		if err != nil {
			sb.err = err
			sb.done = true
			sb.cond.Broadcast()
			data, complete := sb.data, sb.onComplete
			sb.mu.Unlock()
			if errors.Is(err, io.EOF) && complete != nil {
				go complete(data)
			}
			return
		}
		sb.mu.Unlock()
	}
}

func (sb *streamBuffer) Close() error {
	if sb.cancel != nil {
		sb.cancel()
	}
	return sb.closeSource()
}

func (sb *streamBuffer) availableBytes() int64 {
	if sb.stored != nil {
		return sb.contentLength
	}
	return int64(len(sb.data))
}

func (sb *streamBuffer) BufferAhead(pos float64) float64 {
	sb.mu.Lock()
	defer sb.mu.Unlock()
	downloaded := sb.availableBytes()
	if downloaded == 0 {
		return 0
	}
	var bufferedSec float64
	if sb.done && (sb.err == nil || errors.Is(sb.err, io.EOF)) && sb.duration > 0 {
		bufferedSec = sb.duration.Seconds()
	} else if sb.contentLength > 0 && sb.duration > 0 {
		bufferedSec = (float64(downloaded) / float64(sb.contentLength)) * sb.duration.Seconds()
	} else if sb.bitrate > 0 {
		bufferedSec = (float64(downloaded) * 8.0) / float64(sb.bitrate)
	}
	if sb.duration > 0 && bufferedSec > sb.duration.Seconds() {
		bufferedSec = sb.duration.Seconds()
	}
	ahead := bufferedSec - pos
	if ahead < 0 {
		return 0
	}
	return ahead
}

type streamBufferReader struct {
	sb     *streamBuffer
	offset int64
}

func (r *streamBufferReader) Read(p []byte) (int, error) {
	if r.sb.stored != nil {
		n, err := r.sb.stored.ReadAt(p, r.offset)
		r.offset += int64(n)
		return n, err
	}
	r.sb.mu.Lock()
	defer r.sb.mu.Unlock()
	for r.offset >= r.sb.availableBytes() {
		if r.sb.done {
			if r.sb.err != nil && !errors.Is(r.sb.err, io.EOF) {
				return 0, r.sb.err
			}
			return 0, io.EOF
		}
		r.sb.waiting.Add(1)
		r.sb.cond.Wait()
		r.sb.waiting.Add(-1)
	}
	n := copy(p, r.sb.data[r.offset:])
	r.offset += int64(n)
	return n, nil
}

type opusDecoder struct {
	sb           *streamBuffer
	decoder      *puropus.Decoder
	rate         int
	channels     int
	source       *puropus.Source
	indexedBytes int64
	frame        int64
	eof          bool
	eq           eqProcessor
}

func newOpus(sb *streamBuffer) (*opusDecoder, error) {
	decoder, err := puropus.NewDecoder(&streamBufferReader{sb: sb}, puropus.DecodeOptions{})
	if err != nil {
		return nil, err
	}
	return &opusDecoder{sb: sb, decoder: decoder, rate: decoder.SampleRate(), channels: decoder.Channels()}, nil
}

func (d *opusDecoder) SampleRate() int { return d.rate }
func (d *opusDecoder) Channels() int   { return d.channels }
func (d *opusDecoder) Len() int64      { return -1 }
func (d *opusDecoder) Read(samples []float32) (int, error) {
	for {
		if d.eof {
			return 0, io.EOF
		}
		n, err := d.decoder.Read(samples)
		d.eq.apply(samples[:n], d.rate, d.channels)
		d.frame += int64(n / d.Channels())
		if !errors.Is(err, io.EOF) || d.source == nil {
			return n, err
		}
		if n > 0 {
			return n, nil
		}
		if err := d.waitForData(); err != nil {
			return 0, err
		}
		if err := d.SetPosition(d.frame); err != nil {
			return 0, err
		}
	}
}

func (d *opusDecoder) waitForData() error {
	d.sb.mu.Lock()
	defer d.sb.mu.Unlock()
	for d.sb.availableBytes() <= d.indexedBytes && !d.sb.done {
		d.sb.waiting.Add(1)
		d.sb.cond.Wait()
		d.sb.waiting.Add(-1)
	}
	if d.sb.availableBytes() > d.indexedBytes {
		return nil
	}
	return d.sb.err
}

func (d *opusDecoder) index() (bool, error) {
	d.sb.mu.Lock()
	data, done, size := d.sb.data, d.sb.done, d.sb.availableBytes()
	d.sb.mu.Unlock()
	if size != d.indexedBytes {
		var reader io.Reader = bytes.NewReader(data)
		if d.sb.stored != nil {
			reader = io.NewSectionReader(d.sb.stored, 0, size)
		}
		source, err := puropus.ReadPackets(reader)
		if err != nil && (done || !errors.Is(err, puropus.ErrTruncated)) {
			return done, err
		}
		d.source, d.indexedBytes = &source, size
	}
	return done, nil
}

func (d *opusDecoder) SetPosition(frame int64) error {
	frame = max(0, frame)
	complete := false
	if frame > 0 && d.decoder != nil {
		var err error
		complete, err = d.index()
		if err != nil {
			return err
		}
		for time.Duration(frame)*time.Second/time.Duration(d.SampleRate()) >= d.source.Duration() && !complete {
			if err := d.waitForData(); err != nil {
				return err
			}
			complete, err = d.index()
			if err != nil {
				return err
			}
		}
	}
	var decoder *puropus.Decoder
	var err error
	skip := frame
	if d.source != nil && frame > 0 {
		rate := int64(d.SampleRate())
		target := time.Duration(frame) * time.Second / time.Duration(rate)
		if target >= d.source.Duration() {
			d.frame, d.eof = frame, true
			return nil
		}
		cut, err := puropus.Cut(*d.source, puropus.Edit{Keep: []puropus.Interval{{Start: max(0, target-80*time.Millisecond), End: d.source.Duration()}}})
		if err != nil {
			return err
		}
		for _, span := range cut.Spans {
			if !span.Synthetic {
				skip = frame + int64(math.Round(span.Out.Seconds()*float64(rate))) - int64(math.Round(span.In.Seconds()*float64(rate)))
				break
			}
		}
		var encoded bytes.Buffer
		if err := cut.WriteOgg(&encoded); err != nil {
			return err
		}
		decoder, err = puropus.NewDecoder(bytes.NewReader(encoded.Bytes()), puropus.DecodeOptions{})
	} else if d.decoder != nil && !d.eof && frame >= d.frame {
		decoder, skip = d.decoder, frame-d.frame
	} else {
		decoder, err = puropus.NewDecoder(&streamBufferReader{sb: d.sb}, puropus.DecodeOptions{})
	}
	if err != nil {
		return err
	}
	samples := skip * int64(decoder.Channels())
	buffer := make([]float32, 4096)
	for samples > 0 {
		n, err := decoder.Read(buffer[:min(int64(len(buffer)), samples)])
		samples -= int64(n)
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("decoder made no progress")
		}
	}
	d.decoder, d.frame, d.eof = decoder, frame, false
	d.eq.current = nil
	return nil
}

func (d *opusDecoder) Close() error { return d.sb.Close() }

func streamCodecName(decoder audio.Decoder) string {
	switch decoder.(type) {
	case *opusDecoder:
		return "Opus"
	case *aacDecoder:
		return "AAC"
	default:
		return "Unknown"
	}
}

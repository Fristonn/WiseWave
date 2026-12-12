package player

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net/url"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tphakala/go-aac/pcm"
	audiostream "github.com/tphakala/go-audio-stream"
	"github.com/tphakala/go-audio-stream/hlssource"
	"github.com/tphakala/go-m4a"
)

const maxAACSourceBytes = 128 << 20

type aacDecoder struct {
	eq       eqProcessor
	decoder  *pcm.Decoder
	rate     int
	channels int
	length   int64
	frame    int64
	pcmBuf   []byte
	mp4      *m4a.Reader
	pipe     *aacFramePipe
	packed   *packedHLSReader
	hls      *hlssource.Client
	hlsURL   string
	hlsAgent string
	hlsCtx   context.Context
	stopHLS  func() bool
	waiting  atomic.Bool
}

func newM4AAACDecoder(data []byte) (*aacDecoder, error) {
	reader := bytes.NewReader(data)
	container, err := m4a.NewReader(reader)
	if err != nil {
		return nil, err
	}
	info := container.Info()
	if info.Codec != m4a.CodecAACLC || len(info.ASC) == 0 {
		return nil, errors.New("unsupported MP4 audio codec")
	}
	decoder, err := pcm.NewDecoder(container.RawStream(), pcm.WithRawStream(info.ASC))
	if err != nil {
		return nil, err
	}
	d := &aacDecoder{decoder: decoder, rate: info.SampleRate, channels: info.Channels, length: int64(info.Duration.Seconds() * float64(info.SampleRate)), mp4: container}
	if err := d.discardFrames(info.EncoderDelay); err != nil {
		return nil, err
	}
	d.frame = 0
	return d, nil
}

func newHLSAACDecoder(ctx context.Context, sourceURL, userAgent string) (*aacDecoder, error) {
	if userAgent == "" {
		userAgent = audioUserAgent
	}
	d := &aacDecoder{hlsURL: sourceURL, hlsAgent: userAgent, hlsCtx: ctx, length: -1}
	var packedErr error
	if target, err := url.Parse(sourceURL); err == nil && youtubeHLSURL(target) {
		reader, decoder, err := openPackedHLS(ctx, target, userAgent)
		if err == nil {
			info := decoder.Info()
			d.decoder, d.rate, d.channels, d.packed = decoder, info.SampleRate, info.Channels, reader
			return d, nil
		}
		packedErr = err
	}
	if err := d.openHLS(ctx); err != nil {
		return nil, errors.Join(packedErr, err)
	}
	return d, nil
}

func (d *aacDecoder) openHLS(ctx context.Context) error {
	pipe := newAACFramePipe()
	client, err := hlssource.Open(ctx, hlssource.Config{
		URL: d.hlsURL, UserAgent: d.hlsAgent, Timeout: 8 * time.Second, MaxSegmentBytes: 16 << 20, ReadIdle: 60 * time.Second,
		OnFrame:       func(frame audiostream.Frame) { pipe.push(frame.Data) },
		OnCodecUpdate: func(audiostream.CodecUpdate) { pipe.fail(errors.New("HLS audio format changed during playback")) },
	})
	if err != nil {
		return err
	}
	go func() {
		if err := client.Wait(context.Background()); err != nil {
			pipe.fail(err)
		} else {
			pipe.fail(io.EOF)
		}
	}()
	codec, ok := client.Format().Codec.(audiostream.CodecAAC)
	if !ok || len(codec.AudioSpecificConfig) == 0 {
		_ = client.Close()
		return errors.New("HLS stream is not AAC audio")
	}
	decoder, err := pcm.NewDecoder(pipe, pcm.WithRawStream(codec.AudioSpecificConfig))
	if err != nil {
		_ = client.Close()
		return err
	}
	info := decoder.Info()
	d.decoder, d.rate, d.channels, d.pipe, d.hls = decoder, info.SampleRate, info.Channels, pipe, client
	d.stopHLS = context.AfterFunc(d.hlsCtx, func() {
		pipe.fail(d.hlsCtx.Err())
		_ = client.Close()
	})
	return nil
}

func (d *aacDecoder) SampleRate() int { return d.rate }
func (d *aacDecoder) Channels() int   { return d.channels }
func (d *aacDecoder) Len() int64      { return d.length }

func (d *aacDecoder) Read(samples []float32) (int, error) {
	if d.decoder == nil || d.channels == 0 {
		return 0, errors.New("AAC decoder is not initialized")
	}
	if d.length >= 0 {
		remaining := d.length - d.frame
		if remaining <= 0 {
			return 0, io.EOF
		}
		if maxSamples := int(remaining) * d.channels; len(samples) > maxSamples {
			samples = samples[:maxSamples]
		}
	}
	bytesNeeded := len(samples) * 2
	if cap(d.pcmBuf) < bytesNeeded {
		d.pcmBuf = make([]byte, bytesNeeded)
	} else {
		d.pcmBuf = d.pcmBuf[:bytesNeeded]
	}
	d.waiting.Store(d.hls != nil || d.packed != nil)
	n, err := d.decoder.Read(d.pcmBuf)
	d.waiting.Store(false)
	n -= n % (d.channels * 2)
	for i := 0; i < n/2; i++ {
		samples[i] = float32(int16(binary.LittleEndian.Uint16(d.pcmBuf[i*2:]))) / 32768
	}
	d.eq.apply(samples[:n/2], d.rate, d.channels)
	d.frame += int64(n / (d.channels * 2))
	return n / 2, err
}

func (d *aacDecoder) SetPosition(frame int64) error {
	d.eq.current = nil
	frame = max(0, frame)
	if d.mp4 != nil {
		sample, skip, err := d.mp4.SeekTime(time.Duration(frame) * time.Second / time.Duration(d.rate))
		if err != nil {
			return err
		}
		if err := d.mp4.SeekSample(sample); err != nil {
			return err
		}
		if err := d.decoder.Reset(d.mp4.RawStream(), pcm.WithRawStream(d.mp4.Info().ASC)); err != nil {
			return err
		}
		d.frame = frame - skip
		return d.discardFrames(skip)
	}
	if d.packed != nil {
		position := time.Duration(frame) * time.Second / time.Duration(d.rate)
		index := sort.Search(len(d.packed.segments), func(i int) bool {
			return d.packed.segments[i].start > position
		}) - 1
		reader := *d.packed
		ctx, cancel := context.WithTimeout(d.hlsCtx, 12*time.Second)
		defer cancel()
		decoder, err := reader.open(ctx, index)
		if err != nil {
			return err
		}
		d.decoder, d.packed = decoder, &reader
		d.frame = int64(reader.segments[index].start.Seconds() * float64(d.rate))
		return d.discardFrames(frame - d.frame)
	}
	if d.hls == nil {
		return errors.New("AAC stream cannot seek")
	}
	_ = d.Close()
	ctx, cancel := context.WithTimeout(d.hlsCtx, 12*time.Second)
	defer cancel()
	if err := d.openHLS(ctx); err != nil {
		return err
	}
	d.frame = 0
	return d.discardFrames(frame)
}

func (d *aacDecoder) discardFrames(frames int64) error {
	buffer := make([]float32, 4096-(4096%d.channels))
	for frames > 0 {
		want := min(frames, int64(len(buffer)/d.channels))
		n, err := d.Read(buffer[:want*int64(d.channels)])
		frames -= int64(n / d.channels)
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrNoProgress
		}
	}
	return nil
}

func (d *aacDecoder) Close() error {
	if d.hls != nil {
		d.stopHLS()
		_ = d.pipe.Close()
		return d.hls.Close()
	}
	return nil
}

func (d *aacDecoder) BufferAhead(bitrate int) float64 {
	if d.pipe == nil || bitrate <= 0 {
		return 0
	}
	return float64(d.pipe.queued()*8) / float64(bitrate)
}

type aacFramePipe struct {
	mu      sync.Mutex
	cond    *sync.Cond
	frames  [][]byte
	current []byte
	bytes   int
	err     error
	closed  bool
}

func newAACFramePipe() *aacFramePipe {
	p := &aacFramePipe{}
	p.cond = sync.NewCond(&p.mu)
	return p
}

func (p *aacFramePipe) push(frame []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed || p.err != nil || len(frame) == 0 {
		return
	}
	if len(frame) > 65535 || p.bytes+len(frame)+2 > 16<<20 {
		p.err = errors.New("HLS audio buffer limit exceeded")
		p.cond.Broadcast()
		return
	}
	copyFrame := make([]byte, len(frame)+2)
	binary.BigEndian.PutUint16(copyFrame, uint16(len(frame)))
	copy(copyFrame[2:], frame)
	p.frames = append(p.frames, copyFrame)
	p.bytes += len(copyFrame)
	p.cond.Signal()
}

func (p *aacFramePipe) fail(err error) {
	p.mu.Lock()
	if !p.closed && p.err == nil {
		p.err = err
	}
	p.cond.Broadcast()
	p.mu.Unlock()
}

func (p *aacFramePipe) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	for p.current == nil && len(p.frames) == 0 && p.err == nil && !p.closed {
		p.cond.Wait()
	}
	if p.current == nil && len(p.frames) > 0 {
		p.current = p.frames[0]
		p.frames[0] = nil
		p.frames = p.frames[1:]
	}
	if p.current == nil {
		if p.err != nil {
			return 0, p.err
		}
		return 0, io.EOF
	}
	n := copy(dst, p.current)
	p.current = p.current[n:]
	p.bytes -= n
	if len(p.current) == 0 {
		p.current = nil
	}
	return n, nil
}

func (p *aacFramePipe) Close() error {
	p.mu.Lock()
	p.closed = true
	p.frames = nil
	p.current = nil
	p.bytes = 0
	p.cond.Broadcast()
	p.mu.Unlock()
	return nil
}

func (p *aacFramePipe) queued() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bytes
}

package player

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tphakala/go-aac/pcm"
)

const packedPlaylistLimit = 1 << 20
const packedSegmentLimit = 4 << 20

var hlsAttribute = regexp.MustCompile(`(?:^|,)([A-Z0-9-]+)=("[^"]*"|[^,]*)`)
var packedHLSClient = &http.Client{
	Timeout: 8 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || !youtubeHLSURL(req.URL) {
			return errors.New("invalid audio playlist redirect")
		}
		return nil
	},
}

type packedHLSSegment struct {
	url   *url.URL
	start time.Duration
}

type packedHLSReader struct {
	ctx      context.Context
	agent    string
	segments []packedHLSSegment
	duration time.Duration
	next     int
	data     bytes.Reader
}

func youtubeHLSURL(target *url.URL) bool {
	return target != nil && target.Scheme == "https" && target.User == nil &&
		(target.Port() == "" || target.Port() == "443") &&
		(target.Hostname() == "googlevideo.com" || strings.HasSuffix(target.Hostname(), ".googlevideo.com"))
}

func fetchPackedHLS(ctx context.Context, target *url.URL, agent string, limit int64) ([]byte, *url.URL, error) {
	if !youtubeHLSURL(target) {
		return nil, nil, errors.New("invalid audio playlist address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	req.Header.Set("User-Agent", agent)
	resp, err := packedHLSClient.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, nil, audioHTTPStatus(resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err == nil && int64(len(data)) > limit {
		err = errors.New("audio playlist or segment exceeds playback limit")
	}
	return data, resp.Request.URL, err
}

func openPackedHLS(ctx context.Context, target *url.URL, agent string) (*packedHLSReader, *pcm.Decoder, error) {
	data, base, err := fetchPackedHLS(ctx, target, agent, packedPlaylistLimit)
	if err != nil {
		return nil, nil, err
	}
	if rendition := packedAudioRendition(data, base); rendition != nil {
		data, base, err = fetchPackedHLS(ctx, rendition, agent, packedPlaylistLimit)
		if err != nil {
			return nil, nil, err
		}
	}
	segments, duration, err := packedAudioSegments(data, base)
	if err != nil {
		return nil, nil, err
	}
	reader := &packedHLSReader{ctx: ctx, agent: agent, segments: segments, duration: duration}
	decoder, err := reader.open(ctx, 0)
	return reader, decoder, err
}

func packedAudioRendition(data []byte, base *url.URL) *url.URL {
	var selected *url.URL
	selectedRank := -1
	for _, line := range strings.Split(string(data), "\n") {
		attributes, ok := strings.CutPrefix(strings.TrimSpace(line), "#EXT-X-MEDIA:")
		if !ok {
			continue
		}
		values := make(map[string]string)
		for _, match := range hlsAttribute.FindAllStringSubmatch(attributes, -1) {
			values[match[1]] = strings.Trim(match[2], `"`)
		}
		if values["TYPE"] != "AUDIO" || values["URI"] == "" {
			continue
		}
		target, err := base.Parse(values["URI"])
		if err != nil || !youtubeHLSURL(target) {
			continue
		}
		rank := 0
		if values["DEFAULT"] == "YES" {
			rank += 2
		}
		if strings.Contains(target.Path, "/itag/234/") || target.Query().Get("itag") == "234" {
			rank++
		}
		if rank > selectedRank {
			selected, selectedRank = target, rank
		}
	}
	return selected
}

func packedAudioSegments(data []byte, base *url.URL) ([]packedHLSSegment, time.Duration, error) {
	if !bytes.HasPrefix(bytes.TrimSpace(data), []byte("#EXTM3U")) {
		return nil, 0, errors.New("invalid audio playlist header")
	}
	var segments []packedHLSSegment
	var position, duration time.Duration
	end := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "#EXTINF:"):
			value, _, _ := strings.Cut(strings.TrimPrefix(line, "#EXTINF:"), ",")
			seconds, err := strconv.ParseFloat(value, 64)
			if err != nil || !(seconds > 0 && seconds <= 120) {
				return nil, 0, errors.New("invalid audio segment duration")
			}
			duration = time.Duration(seconds * float64(time.Second))
		case line == "#EXT-X-ENDLIST":
			end = true
		case strings.HasPrefix(line, "#EXT-X-MAP:"),
			strings.HasPrefix(line, "#EXT-X-KEY:"),
			strings.HasPrefix(line, "#EXT-X-BYTERANGE:"),
			line == "#EXT-X-GAP":
			return nil, 0, errors.New("unsupported packed audio playlist")
		case line != "" && line[0] != '#' && duration > 0:
			target, err := base.Parse(line)
			if err != nil || !youtubeHLSURL(target) || len(segments) >= 4096 {
				return nil, 0, errors.New("invalid audio segment address or playlist size")
			}
			segments = append(segments, packedHLSSegment{url: target, start: position})
			position += duration
			duration = 0
		}
	}
	if !end || len(segments) == 0 {
		return nil, 0, errors.New("unsupported packed audio playlist")
	}
	return segments, position, nil
}

func (r *packedHLSReader) open(ctx context.Context, index int) (*pcm.Decoder, error) {
	if err := r.fetch(ctx, index); err != nil {
		return nil, err
	}
	return pcm.NewDecoder(r)
}

func (r *packedHLSReader) fetch(ctx context.Context, index int) error {
	data, _, err := fetchPackedHLS(ctx, r.segments[index].url, r.agent, packedSegmentLimit)
	if err != nil {
		return err
	}
	for bytes.HasPrefix(data, []byte("ID3")) {
		if len(data) < 10 || (data[6]|data[7]|data[8]|data[9])&0x80 != 0 {
			return errors.New("invalid ID3 audio header")
		}
		size := 10 + int(data[6])<<21 + int(data[7])<<14 + int(data[8])<<7 + int(data[9])
		if data[3] == 4 && data[5]&0x10 != 0 {
			size += 10
		}
		if size > len(data) {
			return io.ErrUnexpectedEOF
		}
		data = data[size:]
	}
	if len(data) < 7 || data[0] != 0xff || data[1]&0xf6 != 0xf0 {
		return errors.New("unsupported packed audio segment")
	}
	r.data.Reset(data)
	r.next = index + 1
	return nil
}

func (r *packedHLSReader) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	if r.data.Len() == 0 {
		if r.next >= len(r.segments) {
			return 0, io.EOF
		}
		if err := r.fetch(r.ctx, r.next); err != nil {
			return 0, err
		}
	}
	return r.data.Read(dst)
}

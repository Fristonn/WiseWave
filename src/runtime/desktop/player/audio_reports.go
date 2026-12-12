package player

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"wisewave-runtime/desktop/reports"
)

type audioLoadFailure struct {
	code, message, cause, codec string
	bitrate                     int
	duration                    time.Duration
}

func (e *audioLoadFailure) Error() string { return e.message }

func audioCause(err error) string {
	var networkError net.Error
	var status audioHTTPStatus
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.Canceled):
		return "request_cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "request_timeout"
	case errors.Is(err, io.ErrUnexpectedEOF):
		return "truncated_body"
	case errors.Is(err, io.EOF):
		return "end_of_body"
	case errors.Is(err, io.ErrNoProgress):
		return "no_read_progress"
	case errors.As(err, &status):
		return "http_" + strconv.Itoa(int(status))
	case errors.As(err, &networkError):
		if networkError.Timeout() {
			return "request_timeout"
		}
		return "network_error"
	}
	message := strings.ToLower(err.Error())
	switch {
	case strings.Contains(message, "truncated"):
		return "truncated_media"
	case strings.Contains(message, "unsupported"):
		return "unsupported_format"
	case strings.Contains(message, "header"), strings.Contains(message, "container"), strings.Contains(message, "magic"):
		return "invalid_media_header"
	case strings.Contains(message, "exceeds playback limit"):
		return "oversized_media"
	case strings.Contains(message, "invalid audio range"):
		return "invalid_audio_range"
	default:
		return "audio_source_error"
	}
}

func audioResponseCause(response *http.Response, err error) string {
	if response != nil && response.StatusCode >= 100 && response.StatusCode < 600 {
		return "http_" + strconv.Itoa(response.StatusCode)
	}
	return audioCause(err)
}

func audioReportCodec(codec, mime string, hls bool) string {
	if hls {
		return "AAC/HLS"
	}
	switch {
	case strings.EqualFold(codec, "AAC"), strings.Contains(strings.ToLower(mime), "mp4"):
		return "AAC"
	case strings.EqualFold(codec, "Opus"), strings.Contains(strings.ToLower(mime), "opus"):
		return "Opus"
	default:
		return "Unknown"
	}
}

func (p *Playback) reportAudio(song CachedSong, code, message, cause string, playback reports.Playback) {
	p.reports.Add(reports.Event{
		Source: "playback", Code: code, Message: strings.ToLower(message), Cause: cause,
		Song: &reports.Song{ID: song.ID, Title: song.Title, Artist: song.Artist}, Playback: &playback,
	})
}

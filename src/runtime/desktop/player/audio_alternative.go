package player

import (
	"context"
	"errors"
	"time"

	"wisewave-runtime/internal/innertube"
)

func (m *Music) resolveAlternativeAudio(ctx context.Context, id string, maxBitrate int, failedCodec string) (*innertube.ResolvedAudioStream, error) {
	if !videoID.MatchString(id) {
		return nil, errors.New("alternative audio is unavailable for this source")
	}

	var alternate innertube.AudioCodec
	switch failedCodec {
	case "Opus":
		alternate = innertube.CodecAAC
	case "AAC":
		alternate = innertube.CodecOpus
	default:
		return nil, errors.New("alternative audio is unavailable for this format")
	}

	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	options := innertube.StreamOptions{
		PreferredCodec: alternate,
		RequireCodec:   true,
		Validate:       true,
		MaxBitrate:     maxBitrate,
		NativeAudio:    true,
		Timeout:        4 * time.Second,
	}
	stream, err := m.client.ResolveAudio(ctx, id, options)
	if err == nil || ctx.Err() != nil {
		return stream, err
	}
	return m.client.ResolveAudio(ctx, id, options)
}

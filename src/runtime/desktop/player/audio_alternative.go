package player

import (
	"context"
	"time"

	"wisewave-runtime/internal/external/spotify"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/models"
)

func playbackAlternatives(limit int, failedCodec string) []innertube.StreamOptions {
	attempts := []innertube.StreamOptions{{HLSOnly: true, Validate: true, Timeout: 6 * time.Second}}
	switch failedCodec {
	case "Opus":
		attempts = append(attempts, innertube.StreamOptions{PreferredCodec: innertube.CodecAAC, RequireCodec: true, Validate: true, MaxBitrate: limit, NativeAudio: true, Timeout: 6 * time.Second})
	case "AAC", "AAC/HLS":
		attempts = append(attempts, innertube.StreamOptions{PreferredCodec: innertube.CodecOpus, RequireCodec: true, Validate: true, MaxBitrate: limit, NativeAudio: true, Timeout: 6 * time.Second})
	}
	return attempts
}

func (m *Music) matchAlternateProvider(ctx context.Context, track models.Track, provider string) *models.Track {
	if track.DurationSeconds <= 0 || track.DurationSeconds > 86400 ||
		!spotify.SameRecordingIdentity(track.Title, track.Artist, track.Title, track.Artist) {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	switch provider {
	case "saavn":
		return spotify.MatchSaavnRecording(ctx, track, m.saavn)
	case "gaana":
		return spotify.MatchGaanaRecording(ctx, track, m.gaana)
	default:
		return nil
	}
}

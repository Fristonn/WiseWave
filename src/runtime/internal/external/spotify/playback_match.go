package spotify

import (
	"context"
	"errors"
	"strings"

	"wisewave-runtime/internal/external/gaana"
	"wisewave-runtime/internal/external/jiosaavn"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/models"
)

func MatchPlaybackTrack(ctx context.Context, track models.Track, youtube *innertube.Client, saavn *jiosaavn.Client, gaana *gaana.Client) (*models.Track, error) {
	if track.DurationSeconds <= 0 || !SameRecordingIdentity(track.Title, track.Artist, track.Title, track.Artist) {
		return nil, errors.New("Spotify track metadata is incomplete")
	}
	query := strings.TrimSpace(track.Title + " " + track.Artist)
	durationMs := track.DurationSeconds * 1000
	match := func(candidates []models.Track) *models.Track {
		return FindRecordingMatch(track.Title, track.Artist, track.Album, durationMs, candidates)
	}
	if tracks, err := youtube.SearchContext(ctx, query); err == nil {
		if found := match(tracks); found != nil {
			return found, nil
		}
	}
	if tracks, err := saavn.SearchContext(ctx, query); err == nil {
		if found := match(tracks); found != nil {
			return found, nil
		}
	}
	if tracks, err := gaana.SearchContext(ctx, query); err == nil {
		var candidates []models.Track
		checked := 0
		for _, candidate := range tracks {
			if !SameRecordingIdentity(track.Title, track.Artist, candidate.Title, candidate.Artist) {
				continue
			}
			checked++
			if candidate.DurationSeconds <= 0 {
				if detail, err := gaana.GetTrackBySlug(ctx, strings.TrimPrefix(candidate.ID, "gaana:")); err == nil {
					candidate = *detail
				}
			}
			candidates = append(candidates, candidate)
			if checked >= 4 {
				break
			}
		}
		if found := match(candidates); found != nil {
			return found, nil
		}
	}
	return nil, errors.New("couldn't verify a match for this Spotify track")
}

func (c *Client) ResolvePlaybackStream(ctx context.Context, id string, youtube *innertube.Client, saavn *jiosaavn.Client, gaana *gaana.Client) (*innertube.ResolvedAudioStream, error) {
	track, err := c.GetTrack(id)
	if err != nil {
		return nil, err
	}
	matched, err := MatchPlaybackTrack(ctx, *track, youtube, saavn, gaana)
	if err != nil {
		return nil, err
	}
	switch {
	case strings.HasPrefix(matched.ID, "saavn:"):
		return saavn.ResolveAudioStreamContext(ctx, matched.ID, 0)
	case strings.HasPrefix(matched.ID, "gaana:"):
		return gaana.ResolveAudioStreamContext(ctx, matched.ID, 0)
	default:
		return youtube.ResolveAudio(ctx, matched.ID, innertube.StreamOptions{PreferredCodec: innertube.CodecAny, Validate: true})
	}
}

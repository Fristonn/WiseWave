package innertube

import (
	"context"
	"regexp"
	"strings"
	"time"
)

const searchMetadataLimit = 20
const searchMetadataBudget = 1500 * time.Millisecond

var searchMetadataVideoID = regexp.MustCompile("^[A-Za-z0-9_-]{11}$")
var searchMetadataCount = regexp.MustCompile("(?i)^[0-9][0-9., ]*[kmb]? +(plays?|views?)$")

func searchTrackMetadata(item MusicItem) MusicItem {
	if !item.IsTrack() {
		return item
	}
	item.Duration = strings.TrimSpace(item.Duration)
	if !isDurationText(item.Duration) {
		item.Duration = ""
		for _, part := range strings.FieldsFunc(item.Subtitle, func(r rune) bool {
			return r == '\u0007' || r == '\u2022' || r == '\u00b7' || r == '\u2219'
		}) {
			if duration := strings.TrimSpace(part); isDurationText(duration) {
				item.Duration = duration
				break
			}
		}
	}
	if item.AlbumID == "" && (searchMetadataCount.MatchString(item.Album) || isDurationText(item.Album)) {
		item.Album = ""
	}
	return item
}

func mergeSearchTrackMetadata(item, extra MusicItem) MusicItem {
	if item.VideoID == "" || item.VideoID != extra.VideoID || !item.IsTrack() || !extra.IsTrack() {
		return item
	}
	if item.Duration == "" {
		item.Duration = extra.Duration
	}
	if item.Artist == "" && item.Artists == "" {
		item.Artist, item.Artists = extra.Artist, extra.Artists
	}
	if item.ArtistID() == "" && extra.ArtistID() != "" && strings.EqualFold(item.Artists, extra.Artists) {
		item.BrowseID = extra.BrowseID
	}
	if item.Album == "" || (item.AlbumID == "" && extra.AlbumID != "") {
		item.Album, item.AlbumID = extra.Album, extra.AlbumID
	}
	if item.Thumbnail == "" {
		item.Thumbnail = extra.Thumbnail
	}
	item.IsExplicit = item.IsExplicit || extra.IsExplicit
	return item
}

func searchTrackNeedsMetadata(item MusicItem) bool {
	return item.IsTrack() && !item.IsEpisode() &&
		(item.Duration == "" || (item.Artist == "" && item.Artists == ""))
}

func (client *MusicClient) exactSearchTracks(ctx context.Context, ids []string) map[string]MusicItem {
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		wanted[id] = true
	}
	ctx, cancel := context.WithTimeout(ctx, searchMetadataBudget)
	defer cancel()
	raw, err := client.executeAnonymous(ctx, "music/get_queue", map[string]any{"videoIds": ids})
	if err != nil {
		return nil
	}
	items, _, _ := browseParts(decodeResponse(raw), false)
	matches := make(map[string]MusicItem, len(ids))
	for _, item := range items {
		if wanted[item.VideoID] && item.IsTrack() && item.Title != "" {
			item = searchTrackMetadata(item)
			if current, exists := matches[item.VideoID]; exists {
				item = mergeSearchTrackMetadata(current, item)
			}
			matches[item.VideoID] = item
		}
	}
	return matches
}

func (client *MusicClient) enrichSearchMetadata(ctx context.Context, result *SearchResult, fetchMissing bool) {
	metadata := make(map[string]MusicItem)
	order := make([]string, 0, len(result.Items))
	remember := func(item MusicItem) {
		if !item.IsTrack() || !searchMetadataVideoID.MatchString(item.VideoID) {
			return
		}
		item = searchTrackMetadata(item)
		if current, exists := metadata[item.VideoID]; exists {
			item = mergeSearchTrackMetadata(current, item)
		} else {
			order = append(order, item.VideoID)
		}
		metadata[item.VideoID] = item
	}
	remember(result.TopResult)
	for _, section := range result.Sections {
		for _, item := range section.Items {
			remember(item)
		}
	}
	for _, item := range result.Items {
		remember(item)
	}
	if fetchMissing {
		ids := make([]string, 0, searchMetadataLimit)
		for _, id := range order {
			if searchTrackNeedsMetadata(metadata[id]) {
				ids = append(ids, id)
				if len(ids) == searchMetadataLimit {
					break
				}
			}
		}
		if len(ids) > 0 {
			for id, item := range client.exactSearchTracks(ctx, ids) {
				metadata[id] = mergeSearchTrackMetadata(metadata[id], item)
			}
		}
	}
	apply := func(item MusicItem) MusicItem {
		return mergeSearchTrackMetadata(searchTrackMetadata(item), metadata[item.VideoID])
	}
	result.TopResult = apply(result.TopResult)
	for i := range result.Sections {
		for j, item := range result.Sections[i].Items {
			result.Sections[i].Items[j] = apply(item)
		}
	}
	for i, item := range result.Items {
		result.Items[i] = apply(item)
	}
}

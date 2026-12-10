package innertube

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"wisewave-runtime/internal/models"
	"wisewave-runtime/internal/search"
)

const songSearchParams = "EgWKAQIIAWoKEAkQBRAKEAMQBA=="

type SearchFilter struct {
	Label  string `json:"label,omitempty"`
	Params string `json:"params,omitempty"`
}

type SearchOptions struct {
	Params string
}

type SearchResult struct {
	Items             []MusicItem `json:"items"`
	ContinuationToken string      `json:"continuationToken,omitempty"`

	TopResult MusicItem      `json:"topResult,omitempty"`
	Sections  []MusicSection `json:"sections,omitempty"`

	Filters []SearchFilter `json:"filters,omitempty"`
}

type SearchSuggestions struct {
	Queries []string    `json:"queries"`
	Items   []MusicItem `json:"items,omitempty"`
}

type SearchPreview struct {
	Suggestions    []string              `json:"suggestions"`
	Tracks         []models.Track        `json:"tracks"`
	Artists        []CatalogArtist       `json:"artists"`
	Albums         []CatalogAlbum        `json:"albums"`
	Playlists      []CatalogPlaylist     `json:"playlists"`
	TrackSubtitles []SearchTrackSubtitle `json:"trackSubtitles"`
}

type SearchTrackSubtitle struct {
	TrackID  string `json:"trackId"`
	Subtitle string `json:"subtitle"`
}

type SearchEntry struct {
	ID         string        `json:"id"`
	Kind       string        `json:"kind"`
	Title      string        `json:"title"`
	Subtitle   string        `json:"subtitle"`
	ArtworkURL string        `json:"artwork_url"`
	Track      *models.Track `json:"track,omitempty"`
	URL        string        `json:"url,omitempty"`
}

type SearchGroup struct {
	Title string        `json:"title"`
	Items []SearchEntry `json:"items"`
}

type SearchPage struct {
	Top          *SearchEntry   `json:"top,omitempty"`
	Groups       []SearchGroup  `json:"groups"`
	Filters      []SearchFilter `json:"filters"`
	Continuation string         `json:"continuation,omitempty"`
}

func (client *MusicClient) SearchPage(ctx context.Context, query, params, continuation string) (*SearchPage, error) {
	var result *SearchResult
	var err error
	if continuation == "" {
		result, err = client.Search(ctx, query, SearchOptions{Params: params})
	} else {
		result, err = client.ContinueSearch(ctx, continuation, query)
	}
	if err != nil {
		return nil, err
	}
	client.enrichSearchMetadata(ctx, result, continuation == "" && params != songSearchParams)
	page := &SearchPage{Top: searchEntry(result.TopResult), Filters: result.Filters, Continuation: result.ContinuationToken}
	seen := make(map[string]bool)
	for _, section := range result.Sections {
		group := SearchGroup{Title: section.Title}
		for _, item := range section.Items {
			if entry := searchEntry(item); entry != nil {
				seen[entry.ID] = true
				group.Items = append(group.Items, *entry)
			}
		}
		if len(group.Items) > 0 {
			page.Groups = append(page.Groups, group)
		}
	}
	var remaining SearchGroup
	for _, item := range result.Items {
		if entry := searchEntry(item); entry != nil && !seen[entry.ID] {
			seen[entry.ID] = true
			remaining.Items = append(remaining.Items, *entry)
		}
	}
	if len(remaining.Items) > 0 {
		page.Groups = append(page.Groups, remaining)
	}
	return page, nil
}

func searchEntry(item MusicItem) *SearchEntry {
	target := item.Target()
	if item.Title == "" || (target.ID == "" && item.ID == "") {
		return nil
	}
	entry := &SearchEntry{ID: target.ID, Kind: string(item.Kind), Title: item.Title, Subtitle: item.Subtitle, ArtworkURL: UpgradeArtworkURL(item.Thumbnail)}
	switch target.Kind {
	case TargetTrack:
		track := searchTrack(item)
		entry.Track = &track
		entry.Subtitle = searchTrackSubtitle(item)
	case TargetArtist:
		entry.Kind = "artist"
	case TargetAlbum:
		entry.Kind = "album"
	case TargetPlaylist:
		entry.Kind = "playlist"
	case TargetPodcast:
		entry.Kind = "podcast"
		entry.URL = BrowseURL(target.ID)
	default:
		entry.ID = item.ID
		if item.BrowseID != "" {
			entry.URL = BrowseURL(item.BrowseID)
		}
	}
	return entry
}

func searchTrackSubtitle(item MusicItem) string {
	if item.AlbumID == "" || item.Album == "" {
		return item.Subtitle
	}
	for part := range strings.SplitSeq(item.Subtitle, "•") {
		if strings.EqualFold(strings.TrimSpace(part), item.Album) {
			return item.Subtitle
		}
	}
	if item.Subtitle == "" {
		return item.Album
	}
	return item.Subtitle + " • " + item.Album
}

func (client *MusicClient) SearchTracks(ctx context.Context, query string) ([]models.Track, error) {
	result, err := client.Search(ctx, query, SearchOptions{})
	if err != nil {
		return nil, err
	}
	items := make([]MusicItem, 0, len(result.Items)+1)
	items = append(items, result.TopResult)
	items = append(items, result.Items...)
	return searchTracks(items), nil
}

func (client *MusicClient) SearchPreview(ctx context.Context, query string) (*SearchPreview, error) {
	result, err := client.GetSearchSuggestions(ctx, query)
	if err != nil {
		return nil, err
	}
	preview := &SearchPreview{Suggestions: result.Queries, Tracks: searchTracks(result.Items)}
	seen := make(map[Target]bool)
	for _, item := range result.Items {
		target := item.Target()
		if target.ID == "" || item.Title == "" || seen[target] {
			continue
		}
		seen[target] = true
		artwork := UpgradeArtworkURL(item.Thumbnail)
		switch target.Kind {
		case TargetTrack:
			preview.TrackSubtitles = append(preview.TrackSubtitles, SearchTrackSubtitle{TrackID: target.ID, Subtitle: searchTrackSubtitle(item)})
		case TargetArtist:
			preview.Artists = append(preview.Artists, CatalogArtist{ID: target.ID, Name: item.Title, ArtworkURL: artwork})
		case TargetAlbum:
			preview.Albums = append(preview.Albums, CatalogAlbum{ID: target.ID, Title: item.Title, Artist: item.Artists, ArtworkURL: artwork})
		case TargetPlaylist:
			preview.Playlists = append(preview.Playlists, CatalogPlaylist{ID: target.ID, Title: item.Title, Author: item.Owner, ArtworkURL: artwork})
		}
	}
	return preview, nil
}

func searchTracks(items []MusicItem) []models.Track {
	tracks := make([]models.Track, 0, len(items))
	seen := make(map[string]bool)
	for _, item := range items {
		if !item.IsTrack() || item.IsEpisode() || item.Title == "" || seen[item.VideoID] {
			continue
		}
		seen[item.VideoID] = true
		tracks = append(tracks, searchTrack(item))
	}
	return tracks
}

func searchTrack(item MusicItem) models.Track {
	artist := item.Artists
	if artist == "" {
		artist = item.Artist
	}
	return models.Track{
		ID: item.VideoID, Title: item.Title, Artist: artist, ArtistID: item.ArtistID(),
		Album: item.Album, AlbumID: item.AlbumID, Duration: item.Duration,
		DurationSeconds: parseDurationSeconds(item.Duration), AlbumArtURL: UpgradeArtworkURL(item.Thumbnail),
		StreamURL: "/api/v1/stream/" + item.VideoID, IsExplicit: item.IsExplicit,
	}
}

func (client *MusicClient) TrackByVideoID(ctx context.Context, id string) (*models.Track, error) {
	var exact MusicItem
	if searchMetadataVideoID.MatchString(id) {
		exact = client.exactSearchTracks(ctx, []string{id})[id]
		if exact.Title != "" && !searchTrackNeedsMetadata(exact) {
			track := searchTrack(exact)
			return &track, nil
		}
	}
	result, err := client.GetUpNext(ctx, UpNextOptions{VideoID: id})
	if err == nil {
		for _, item := range result.Items {
			if item.VideoID == id && item.Title != "" {
				item = mergeSearchTrackMetadata(searchTrackMetadata(item), exact)
				track := searchTrack(item)
				return &track, nil
			}
		}
	}
	if exact.Title != "" {
		track := searchTrack(exact)
		return &track, nil
	}
	if err != nil {
		return nil, err
	}
	return nil, errors.New("youtube: requested track was not found")
}

func (client *MusicClient) SearchSongs(ctx context.Context, query, token string) (*search.SongPage, error) {
	var result *SearchResult
	var err error
	if token == "" {
		result, err = client.Search(ctx, query, SearchOptions{Params: songSearchParams})
	} else {
		result, err = client.ContinueSearch(ctx, token, query)
	}
	if err != nil {
		return nil, err
	}
	tracks := make([]models.Track, 0, len(result.Items))
	for _, item := range result.Items {
		if item.Kind != KindTrack || !item.IsTrack() || item.Title == "" {
			continue
		}
		tracks = append(tracks, searchTrack(item))
	}
	return &search.SongPage{Tracks: tracks, Continuation: result.ContinuationToken}, nil
}

func (client *MusicClient) Search(ctx context.Context, query string, options SearchOptions) (*SearchResult, error) {
	if strings.TrimSpace(query) == "" {
		return nil, errors.New("youtube: search query is required")
	}
	payload := map[string]any{"query": query}
	if options.Params != "" {

		payload["params"] = options.Params
	}
	raw, err := client.executeAnonymous(ctx, "search", payload)
	if err != nil {
		return nil, err
	}
	result := client.newSearchResult(raw)
	client.rememberSearchPage(query, result, search.PageState{})
	return result, nil
}

func (client *MusicClient) ContinueSearch(ctx context.Context, token string, originalQuery ...string) (*SearchResult, error) {
	if strings.TrimSpace(token) == "" {
		return nil, errors.New("youtube: search continuation token is required")
	}
	state := client.searchState.Page(token)
	query := state.Query
	if len(originalQuery) > 0 && strings.TrimSpace(originalQuery[0]) != "" {
		if query != "" && search.Normalize(query) != search.Normalize(originalQuery[0]) {
			return nil, errors.New("youtube: continuation query mismatch")
		}
		query = originalQuery[0]
	}
	if len(query) > 512 || len(token) > 8192 {
		return nil, errors.New("youtube: invalid search continuation")
	}
	raw, err := client.executeAnonymous(ctx, "search", map[string]any{"continuation": token})
	if err != nil {
		return nil, err
	}
	result := client.newSearchResult(raw)
	if query != "" {
		items := make([]MusicItem, 0, len(result.Items))
		for _, item := range result.Items {
			if !item.IsTrack() || !state.Seen[item.VideoID] {
				items = append(items, item)
			}
		}
		result.Items = items
		client.rememberSearchPage(query, result, state)
	}
	return result, nil
}

func (client *MusicClient) GetSearchSuggestions(ctx context.Context, input string) (*SearchSuggestions, error) {
	if strings.TrimSpace(input) == "" {
		return nil, errors.New("youtube: suggestion input is required")
	}
	raw, err := client.executeAnonymous(ctx, "music/get_search_suggestions", map[string]any{"input": input})
	if err != nil {
		return nil, err
	}
	root := decodeResponse(raw)
	items, _, _ := browseParts(root, false)
	return &SearchSuggestions{Queries: searchSuggestions(root), Items: items}, nil
}

func searchSuggestions(root any) []string {
	var suggestions []string
	seen := make(map[string]struct{})
	var walk func(any)
	walk = func(value any) {
		switch node := value.(type) {
		case []any:
			for _, child := range node {
				walk(child)
			}
		case *jsonObject:
			if renderer, ok := node.get("searchSuggestionRenderer").(*jsonObject); ok {
				if text := rendererText(renderer.get("suggestion")); text != "" {
					if _, exists := seen[text]; !exists {
						seen[text] = struct{}{}
						suggestions = append(suggestions, text)
					}
				}
			}
			for _, member := range node.members {
				walk(member.value)
			}
		}
	}
	walk(root)
	return suggestions
}

func (client *MusicClient) newSearchResult(raw json.RawMessage) *SearchResult {
	root := decodeResponse(raw)
	items, sections, top := browseParts(root, true)
	return &SearchResult{
		Items: items, TopResult: top, Sections: sections, Filters: searchFilters(root),
		ContinuationToken: continuationToken(root),
	}
}

func searchFilters(root any) []SearchFilter {
	cloud := findRenderer(root, "chipCloudRenderer")
	if cloud == nil {
		return nil
	}
	chips, _ := cloud.get("chips").([]any)
	filters := make([]SearchFilter, 0, len(chips))
	for _, value := range chips {
		chip, ok := value.(*jsonObject)
		if !ok {
			continue
		}
		renderer, ok := chip.get("chipCloudChipRenderer").(*jsonObject)
		if !ok {
			continue
		}
		filters = append(filters, SearchFilter{
			Label:  rendererText(renderer.get("text")),
			Params: searchEndpointParams(renderer),
		})
	}
	return filters
}

func searchEndpointParams(renderer *jsonObject) string {
	endpoint, ok := renderer.get("navigationEndpoint").(*jsonObject)
	if !ok {
		return ""
	}
	search, ok := endpoint.get("searchEndpoint").(*jsonObject)
	if !ok {
		return ""
	}
	params, _ := search.get("params").(string)
	return params
}

func (client *MusicClient) rememberSearchPage(query string, result *SearchResult, previous search.PageState) {
	ids := make([]string, 0, len(result.Items))
	for _, item := range result.Items {
		if item.IsTrack() {
			ids = append(ids, item.VideoID)
		}
	}
	client.searchState.RememberPage(query, result.ContinuationToken, ids, previous)
}

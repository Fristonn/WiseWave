package innertube

import (
	"fmt"
	"strings"
	"wisewave-runtime/internal/models"
)

func chartPlaylists(root interface{}) []string {
	var ids []string
	seen := map[string]bool{}
	walkCatalog(root, func(node map[string]interface{}) {
		if len(ids) >= 3 {
			return
		}
		shelf := object(node["musicCarouselShelfRenderer"])
		for _, item := range array(shelf["contents"]) {
			renderer := object(object(item)["musicTwoRowItemRenderer"])
			candidate := stringValue(object(object(renderer["navigationEndpoint"])["browseEndpoint"])["browseId"])
			if strings.HasPrefix(candidate, "VL") && !seen[candidate] {
				ids = append(ids, candidate)
				seen[candidate] = true
				if len(ids) >= 3 {
					return
				}
			}
		}
	})
	return ids
}
func (client *Client) Popular() ([]models.Track, error) {
	return client.PopularTracks(20)
}

func (client *Client) PopularTracks(limit int) ([]models.Track, error) {
	if limit <= 0 {
		return []models.Track{}, nil
	}
	root, err := client.browse("FEmusic_charts")
	if err != nil {
		return nil, err
	}
	ids := chartPlaylists(root)
	if len(ids) == 0 {
		return nil, fmt.Errorf("charts unavailable")
	}
	var tracks []models.Track
	seen := map[string]bool{}
	for i, id := range ids {
		playlist, err := client.browse(id)
		if err != nil {
			if i == 0 {
				return nil, err
			}
			continue
		}
		_, _, items := catalogItems(playlist)
		if i == 0 && len(items) == 0 {
			return nil, fmt.Errorf("charts unavailable")
		}
		for _, track := range items {
			if seen[track.ID] {
				continue
			}
			seen[track.ID] = true
			tracks = append(tracks, track)
			if len(tracks) == limit {
				return tracks, nil
			}
		}
	}
	return tracks, nil
}

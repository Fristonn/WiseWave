package spotify

import (
	"wisewave-runtime/internal/models"
	"wisewave-runtime/internal/search"
)

const MinimumRecordingScore = 95

func SameRecordingIdentity(title, artist, candidateTitle, candidateArtist string) bool {
	title = search.Normalize(title)
	artist = search.Normalize(artist)
	return title != "" && artist != "" && artist != "unknown artist" &&
		title == search.Normalize(candidateTitle) && artist == search.Normalize(candidateArtist)
}

func MatchScore(title, artist string, durationMs int, candidate models.Track) int {
	if durationMs <= 0 || candidate.DurationSeconds <= 0 || !SameRecordingIdentity(title, artist, candidate.Title, candidate.Artist) {
		return 0
	}
	difference := durationMs - candidate.DurationSeconds*1000
	if difference < 0 {
		difference = -difference
	}
	return max(0, 100-(difference+999)/1000)
}

func FindRecordingMatch(title, artist, album string, durationMs int, candidates []models.Track) *models.Track {
	album = search.Normalize(album)
	var best *models.Track
	bestScore, bestAlbum, ambiguous := 0, false, false
	for index := range candidates {
		candidate := &candidates[index]
		score := MatchScore(title, artist, durationMs, *candidate)
		if candidate.ID == "" || score < MinimumRecordingScore {
			continue
		}
		sameAlbum := album != "" && album == search.Normalize(candidate.Album)
		if (sameAlbum && !bestAlbum) || (sameAlbum == bestAlbum && score > bestScore) {
			best, bestScore, bestAlbum, ambiguous = candidate, score, sameAlbum, false
		} else if score == bestScore && sameAlbum == bestAlbum && best != nil && candidate.ID != best.ID {
			ambiguous = true
		}
	}
	if ambiguous {
		return nil
	}
	return best
}

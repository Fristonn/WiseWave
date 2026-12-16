package spotify

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"wisewave-runtime/internal/external/spotify"
	"wisewave-runtime/internal/models"
)

var SpotifyImportChanged = mygo.NewEvent[SpotifyImportStatus]("spotify-import-changed")

const (
	spotifyImportWorkers = 3
)

type SpotifyImportStatus struct {
	Phase    string `json:"phase"`
	SourceID string `json:"source_id"`
	Title    string `json:"title"`
	Done     int    `json:"done"`
	Total    int    `json:"total"`
	Matched  int    `json:"matched"`
	Error    string `json:"error"`
	Stage    string `json:"stage"`
}

type SpotifyImportResult struct {
	SourceID string         `json:"source_id"`
	Title    string         `json:"title"`
	CoverURL string         `json:"cover_url"`
	Liked    bool           `json:"liked"`
	Tracks   []models.Track `json:"tracks"`
	Matched  int            `json:"matched"`
	Failed   int            `json:"failed"`
	Total    int            `json:"total"`
}

type trackSearcher func(ctx context.Context, query string) ([]models.Track, error)

func WireSpotifySearch(a *SpotifyAccount, search trackSearcher) {
	if a == nil {
		return
	}
	a.mu.Lock()
	a.search = search
	a.mu.Unlock()
}

func (a *SpotifyAccount) ImportStatus() SpotifyImportStatus {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.importStatusLocked()
}

func (a *SpotifyAccount) Import(sourceID string) (SpotifyImportResult, error) {
	sourceID = strings.TrimSpace(sourceID)
	if sourceID == "" {
		return SpotifyImportResult{}, errors.New("Nothing to import")
	}

	a.mu.Lock()
	if a.importing {
		a.mu.Unlock()
		return SpotifyImportResult{}, errors.New("An import is already running")
	}
	if a.spDc == "" || a.search == nil {
		a.mu.Unlock()
		return SpotifyImportResult{}, errors.New("spotify is not linked or search is unavailable")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	epoch, spDc, spKey, search, library := a.epoch, a.spDc, a.spKey, a.search, a.library
	a.importCancel, a.importing = cancel, true
	a.importErr, a.importSource, a.importStage = "", sourceID, "fetching"
	a.importDone, a.importTotal, a.importMatched = 0, 0, 0
	a.mu.Unlock()
	a.emitImport()

	update := func(change func()) bool {
		a.mu.Lock()
		if a.epoch != epoch {
			a.mu.Unlock()
			return false
		}
		change()
		a.mu.Unlock()
		a.emitImport()
		return true
	}
	accountChanged := errors.New("spotify account changed during import")
	finish := func(result SpotifyImportResult, err error) (SpotifyImportResult, error) {
		if !update(func() {
			a.importing, a.importCancel = false, nil
			if err != nil {
				a.importErr, a.importStage = err.Error(), "error"
			} else {
				a.importDone, a.importMatched, a.importStage = result.Total, result.Matched, "complete"
			}
		}) {
			return SpotifyImportResult{}, accountChanged
		}
		return result, err
	}
	progress := func(loaded, total int) {
		update(func() { a.importTotal, a.importDone = total, loaded })
	}
	liked := sourceID == "liked"
	title, cover := "Playlist", ""
	var sourceTracks []spotify.SourceTrack
	var err error
	if liked {
		title = "Liked Songs"
		sourceTracks, err = spotify.FetchLikedTracks(ctx, spDc, spKey, progress)
	} else {
		if library != nil {
			for _, playlist := range library.Playlists {
				if playlist.ID == sourceID {
					title, cover = playlist.Name, playlist.ImageURL
					break
				}
			}
		}
		sourceTracks, err = spotify.FetchPlaylistTracks(ctx, spDc, spKey, sourceID, progress)
	}
	if err != nil {
		return finish(SpotifyImportResult{}, err)
	}
	if !update(func() {
		a.importTotal, a.importDone, a.importMatched, a.importStage = len(sourceTracks), 0, 0, "matching"
	}) {
		return SpotifyImportResult{}, accountChanged
	}
	matched, err := matchSourceTracks(ctx, sourceTracks, search, func(done, total, hits int) {
		update(func() {
			a.importDone, a.importTotal = max(a.importDone, done), total
			a.importMatched = max(a.importMatched, hits)
		})
	})
	if err != nil {
		return finish(SpotifyImportResult{}, err)
	}
	result := SpotifyImportResult{
		SourceID: sourceID, Title: title, CoverURL: cover, Liked: liked,
		Tracks: matched, Matched: len(matched), Failed: len(sourceTracks) - len(matched), Total: len(sourceTracks),
	}
	return finish(result, nil)
}

func (a *SpotifyAccount) clearImportLocked() {
	if a.importCancel != nil {
		a.importCancel()
	}
	a.importCancel, a.importing = nil, false
	a.importErr, a.importSource, a.importStage = "", "", ""
	a.importDone, a.importTotal, a.importMatched = 0, 0, 0
}

func (a *SpotifyAccount) emitImport() {
	_ = SpotifyImportChanged.Broadcast(a.ImportStatus())
}

func (a *SpotifyAccount) importStatusLocked() SpotifyImportStatus {
	phase := "idle"
	switch {
	case a.importing:
		phase = "importing"
	case a.importErr != "":
		phase = "error"
	}
	return SpotifyImportStatus{
		Phase:    phase,
		SourceID: a.importSource,
		Title:    a.importSource,
		Done:     a.importDone,
		Total:    a.importTotal,
		Matched:  a.importMatched,
		Error:    a.importErr,
		Stage:    a.importStage,
	}
}

func matchSourceTracks(ctx context.Context, source []spotify.SourceTrack, search trackSearcher, onProgress func(done, total, matched int)) ([]models.Track, error) {
	if len(source) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	type slot struct {
		index int
		track models.Track
		ok    bool
	}
	out := make([]slot, len(source))
	jobs := make(chan int, len(source))
	for i := range source {
		jobs <- i
	}
	close(jobs)

	var mu sync.Mutex
	var searchErr error
	done := 0
	hits := 0
	workers := spotifyImportWorkers
	if workers > len(source) {
		workers = len(source)
	}
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for index := range jobs {
				if ctx.Err() != nil {
					return
				}
				track, ok, err := matchOneTrack(ctx, source[index], search)
				mu.Lock()
				if err != nil {
					if searchErr == nil {
						searchErr = err
						cancel()
					}
					mu.Unlock()
					return
				}
				out[index] = slot{index: index, track: track, ok: ok}
				done++
				if ok {
					hits++
				}
				currentDone, currentHits := done, hits
				mu.Unlock()
				if onProgress != nil {
					onProgress(currentDone, len(source), currentHits)
				}
			}
		}()
	}
	wg.Wait()
	if searchErr != nil {
		return nil, searchErr
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}

	matched := make([]models.Track, 0, len(source))
	for _, item := range out {
		if item.ok {
			matched = append(matched, item.track)
		}
	}
	return matched, nil
}

func matchOneTrack(ctx context.Context, item spotify.SourceTrack, search trackSearcher) (models.Track, bool, error) {
	query := spotify.BuildSearchQuery(item)
	if query == "" {
		return models.Track{}, false, nil
	}
	candidates, err := search(ctx, query)
	if err != nil {
		timer := time.NewTimer(250 * time.Millisecond)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return models.Track{}, false, ctx.Err()
		case <-timer.C:
			candidates, err = search(ctx, query)
		}
		if err != nil {
			return models.Track{}, false, errors.New("couldn't search for your spotify songs. try again")
		}
	}
	if err := ctx.Err(); err != nil {
		return models.Track{}, false, err
	}
	best := spotify.FindRecordingMatch(item.Title, item.Artist, "", item.DurationMs, candidates)
	if best == nil {
		return models.Track{}, false, nil
	}
	return *best, true, nil
}

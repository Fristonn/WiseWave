package lyrics

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"sync"
	"time"
	"wisewave-runtime/internal/innertube"
)

type cachedRecord struct {
	record    *Record
	expiresAt time.Time
}
type lyricsFlight struct {
	ready  chan struct{}
	record *Record
	err    error
}
type Service struct {
	providers []Provider
	cache     map[string]cachedRecord
	flights   map[string]*lyricsFlight
	cacheLock sync.RWMutex
	disk      *recordCache
}

var cacheVideoID = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

func NewService(client *innertube.MusicClient) *Service {
	return &Service{providers: []Provider{NewYouLyPlusProvider(), NewPaxSenixProvider(), NewUnisonProvider(), NewBetterLyricsProvider(), NewSimpMusicProvider(), NewLrclibProvider(), NewKugouProvider(), NewLrcRedProvider(), NewAmllProvider(), NewYouTubeSubtitleProvider(), NewYouTubeMusicProvider(client)}, cache: make(map[string]cachedRecord), flights: make(map[string]*lyricsFlight), disk: newRecordCache()}
}

func (s *Service) FetchLyrics(title, artist, album string, durationSeconds int) (*Record, error) {
	return s.FetchLyricsForTrack(TrackMeta{Title: title, Artist: artist, Album: album, DurationSeconds: durationSeconds, DurationMs: int64(durationSeconds) * 1000})
}

func lyricsCacheKey(meta TrackMeta) string {
	if cacheVideoID.MatchString(meta.VideoID) {
		return fmt.Sprintf("youtube:%s:%d:%d", meta.VideoID, meta.DurationMs, meta.DurationSeconds)
	}
	normalize := func(value string) string { return strings.ToLower(strings.Join(strings.Fields(value), " ")) }
	value, _ := json.Marshal([]interface{}{normalize(meta.Title), normalize(meta.Artist), normalize(meta.Album), meta.DurationSeconds, meta.DurationMs, meta.VideoID, meta.ISRC, meta.SpotifyID})
	return string(value)
}

func cloneRecord(record *Record) *Record {
	if record == nil {
		return nil
	}
	result := *record
	result.PlainLyrics = wordTimestampPattern.ReplaceAllString(result.PlainLyrics, "")
	result.SyncedLyrics = wordTimestampPattern.ReplaceAllString(result.SyncedLyrics, "")
	result.Lines = append([]Line(nil), record.Lines...)
	for i := range result.Lines {
		result.Lines[i].Text = wordTimestampPattern.ReplaceAllString(result.Lines[i].Text, "")
		result.Lines[i].Syllables = append([]Syllable(nil), record.Lines[i].Syllables...)
		for j := range result.Lines[i].Syllables {
			result.Lines[i].Syllables[j].Text = wordTimestampPattern.ReplaceAllString(result.Lines[i].Syllables[j].Text, "")
		}
	}
	return &result
}

func (s *Service) FetchLyricsForTrack(meta TrackMeta, refresh ...bool) (*Record, error) {
	meta.Title = strings.TrimSpace(meta.Title)
	meta.Artist = strings.TrimSpace(meta.Artist)
	if meta.Title == "" || meta.Artist == "" {
		return nil, fmt.Errorf("title and artist are required")
	}
	if meta.DurationMs == 0 {
		meta.DurationMs = int64(meta.DurationSeconds) * 1000
	}
	key := lyricsCacheKey(meta)
	force := len(refresh) > 0 && refresh[0]
	s.cacheLock.Lock()
	if !force {
		if cached, ok := s.cache[key]; ok && time.Now().Before(cached.expiresAt) && lyricsDurationMatches(meta, cached.record.Duration) {
			record := cloneRecord(cached.record)
			s.cacheLock.Unlock()
			return record, nil
		}
		record := s.disk.get(key)
		if record == nil && cacheVideoID.MatchString(meta.VideoID) {
			record = compatibleLegacyLyrics(s.disk.get("youtube:"+meta.VideoID), meta)
		}
		if record != nil && lyricsDurationMatches(meta, record.Duration) {
			if s.cache == nil {
				s.cache = make(map[string]cachedRecord)
			}
			s.trimMemoryCache(key)
			s.cache[key] = cachedRecord{record: record, expiresAt: time.Now().Add(24 * time.Hour)}
			s.cacheLock.Unlock()
			return cloneRecord(record), nil
		}
	}
	if s.flights == nil {
		s.flights = make(map[string]*lyricsFlight)
	}
	flight := s.flights[key]
	if force && flight != nil {
		select {
		case <-flight.ready:
			flight = nil
		default:
		}
	}
	if flight == nil {
		if len(s.flights) >= 32 {
			s.cacheLock.Unlock()
			return nil, fmt.Errorf("lyrics busy, please try again")
		}
		if force {
			delete(s.cache, key)
		}
		flight = &lyricsFlight{ready: make(chan struct{})}
		s.flights[key] = flight
		go s.collectLyrics(meta, key, flight)
	}
	s.cacheLock.Unlock()
	<-flight.ready
	return cloneRecord(flight.record), flight.err
}

func documentQuality(doc *LyricsDocument) int {
	if doc == nil {
		return 0
	}
	for _, line := range doc.Lines {
		if len(line.Syllables) > 0 {
			return 3
		}
	}
	if doc.SyncedLyrics != "" {
		return 2
	}
	if doc.PlainLyrics != "" || doc.Instrumental {
		return 1
	}
	return 0
}

func recordDocument(doc *LyricsDocument) *Record {
	return &Record{Source: doc.Source, SourceURL: doc.SourceURL, Contributor: doc.Contributor, ContributorURL: doc.ContributorURL, Type: doc.Type, TrackName: doc.TrackName, ArtistName: doc.ArtistName, AlbumName: doc.AlbumName, Duration: doc.Duration, Instrumental: doc.Instrumental, PlainLyrics: doc.PlainLyrics, SyncedLyrics: doc.SyncedLyrics, Lines: doc.Lines}
}

func (s *Service) PruneExpiredMemory(now time.Time) {
	s.cacheLock.Lock()
	defer s.cacheLock.Unlock()
	s.pruneExpiredMemory(now)
}

func (s *Service) pruneExpiredMemory(now time.Time) {
	for key, cached := range s.cache {
		if !now.Before(cached.expiresAt) {
			delete(s.cache, key)
		}
	}
}

func (s *Service) trimMemoryCache(key string) {
	if _, exists := s.cache[key]; exists || len(s.cache) < 256 {
		return
	}
	s.pruneExpiredMemory(time.Now())
	if len(s.cache) >= 256 {
		for entry := range s.cache {
			delete(s.cache, entry)
			break
		}
	}
}

func (s *Service) cacheDocument(key string, flight *lyricsFlight, doc *LyricsDocument, refining bool) {
	s.cacheLock.Lock()
	defer s.cacheLock.Unlock()
	if s.flights[key] != flight {
		return
	}
	if s.cache == nil {
		s.cache = make(map[string]cachedRecord)
	}
	s.trimMemoryCache(key)
	record := cloneRecord(recordDocument(doc))
	record.Refining = refining
	ttl := 24 * time.Hour
	if doc.rejectedTiming && !refining {
		ttl = time.Minute
	}
	s.cache[key] = cachedRecord{record: record, expiresAt: time.Now().Add(ttl)}
	if !refining && !doc.rejectedTiming {
		s.disk.put(key, record)
	}
}

func (s *Service) collectLyrics(meta TrackMeta, key string, flight *lyricsFlight) {
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	results := make(chan *LyricsDocument, len(s.providers))
	for _, provider := range s.providers {
		go func(provider Provider) {
			doc, err := provider.Fetch(ctx, meta)
			if err != nil {
				doc = nil
			} else if doc != nil && !lyricsDurationMatches(meta, doc.Duration) {
				doc = nil
			} else if doc != nil {
				doc = withoutCollapsedLyricTiming(doc)
				doc.Source = provider.Name()
			}
			results <- doc
		}(provider)
	}
	var grace *time.Timer
	var graceChannel <-chan time.Time
	defer func() {
		if grace != nil {
			grace.Stop()
		}
		s.cacheLock.Lock()
		if s.flights[key] == flight {
			delete(s.flights, key)
		}
		s.cacheLock.Unlock()
	}()
	var best *LyricsDocument
	published := false
	remaining := len(s.providers)
	publish := func() {
		if published {
			return
		}
		published = true
		if best == nil {
			flight.err = fmt.Errorf("lyrics unavailable for this track")
		} else {
			flight.record = cloneRecord(recordDocument(best))
			flight.record.Refining = remaining > 0 && documentQuality(best) < 3
			s.cacheDocument(key, flight, best, flight.record.Refining)
		}
		close(flight.ready)
	}
	finish := func() {
		cancel()
		publish()
		if best != nil {
			s.cacheDocument(key, flight, best, false)
		}
	}
	for remaining > 0 {
		select {
		case doc := <-results:
			remaining--
			quality, bestQuality := documentQuality(doc), documentQuality(best)
			if quality > bestQuality || (quality == bestQuality && best != nil && best.rejectedTiming && doc != nil && !doc.rejectedTiming) {
				best = doc
				if best.TrackName == "" {
					best.TrackName = meta.Title
				}
				if best.ArtistName == "" {
					best.ArtistName = meta.Artist
				}
				if best.AlbumName == "" {
					best.AlbumName = meta.Album
				}
				if published {
					s.cacheDocument(key, flight, best, remaining > 0 && documentQuality(best) < 3)
				}
				if documentQuality(best) == 3 {
					finish()
					return
				}
				if !published && grace == nil {
					grace = time.NewTimer(400 * time.Millisecond)
					graceChannel = grace.C
				}
			}
		case <-graceChannel:
			publish()
			graceChannel = nil
		case <-ctx.Done():
			finish()
			return
		}
	}
	finish()
}

func compatibleLegacyLyrics(record *Record, meta TrackMeta) *Record {
	if record == nil || meta.DurationMs < 0 || record.Duration != float64(meta.DurationMs)/1000 {
		return nil
	}
	if len(record.Lines) == 0 {
		if record.SyncedLyrics == "" {
			return record
		}
		return nil
	}
	var end int64
	for _, line := range record.Lines {
		if line.StartTimeMs < 0 || line.StartTimeMs > meta.DurationMs || line.EndTimeMs > meta.DurationMs {
			return nil
		}
		end = max(end, line.EndTimeMs)
		for _, word := range line.Syllables {
			if word.StartTimeMs < 0 || word.StartTimeMs > meta.DurationMs || word.EndTimeMs > meta.DurationMs {
				return nil
			}
		}
	}
	if !strings.HasPrefix(record.Source, "youtube_") || end == meta.DurationMs {
		return record
	}
	return nil
}

func lyricsDurationMatches(meta TrackMeta, duration float64) bool {
	if math.IsNaN(duration) || math.IsInf(duration, 0) || duration < 0 {
		return false
	}
	if duration == 0 || meta.DurationSeconds <= 0 {
		return true
	}
	return math.Abs(duration-float64(meta.DurationSeconds)) <= math.Max(3, float64(meta.DurationSeconds)*.02)
}

func (s *Service) FetchDocument(meta TrackMeta) (*LyricsDocument, error) {
	record, err := s.FetchLyricsForTrack(meta)
	if err != nil {
		return nil, err
	}
	return &LyricsDocument{Source: record.Source, SourceURL: record.SourceURL, Contributor: record.Contributor, ContributorURL: record.ContributorURL, Type: record.Type, TrackName: record.TrackName, ArtistName: record.ArtistName, AlbumName: record.AlbumName, Duration: record.Duration, Instrumental: record.Instrumental, PlainLyrics: record.PlainLyrics, SyncedLyrics: record.SyncedLyrics, Lines: record.Lines}, nil
}

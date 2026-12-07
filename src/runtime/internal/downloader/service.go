package downloader

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"wisewave-runtime/internal/cache"
	"wisewave-runtime/internal/external/gaana"
	"wisewave-runtime/internal/external/jiosaavn"
	"wisewave-runtime/internal/external/spotify"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/lyrics"
	"wisewave-runtime/internal/models"
	"wisewave-runtime/internal/storage"
)

type DownloadResult struct {
	TrackID         string `json:"track_id"`
	Title           string `json:"title"`
	Artist          string `json:"artist"`
	Album           string `json:"album"`
	AudioFilePath   string `json:"audio_file_path"`
	LyricsFilePath  string `json:"lyrics_file_path,omitempty"`
	TtmlFilePath    string `json:"ttml_file_path,omitempty"`
	FileSizeBytes   int64  `json:"file_size_bytes"`
	HasSyncedLrc    bool   `json:"has_synced_lrc"`
	HasTtmlSyllable bool   `json:"has_ttml_syllable"`
}

type OfflineTrack struct {
	IsExplicit      bool   `json:"is_explicit,omitempty"`
	ID              string `json:"id"`
	Title           string `json:"title"`
	Artist          string `json:"artist"`
	Album           string `json:"album"`
	AudioFileName   string `json:"audio_file_name"`
	AudioFilePath   string `json:"audio_file_path"`
	LyricsFilePath  string `json:"lyrics_file_path,omitempty"`
	TtmlFilePath    string `json:"ttml_file_path,omitempty"`
	FileSizeBytes   int64  `json:"file_size_bytes"`
	HasLyrics       bool   `json:"has_lyrics"`
	HasTtml         bool   `json:"has_ttml"`
	ModifiedAt      int64  `json:"modified_at"`
	Duration        string `json:"duration"`
	DurationSeconds int    `json:"duration_seconds"`
	AlbumArtURL     string `json:"album_art_url"`
}

type Service struct {
	catalog        *storage.Catalog
	mediaDir       string
	offlineDir     string
	tube           *innertube.Client
	saavn          *jiosaavn.Client
	gaana          *gaana.Client
	spotify        *spotify.Client
	lyricsService  *lyrics.Service
	streamCache    *cache.StreamCache
	httpClient     *http.Client
	trackLocks     sync.Map
	streamResolver func(string, string, string) (string, error)
	streamOpener   func(string) (*http.Response, error)
	perSongFolders bool
	onProgress     func(string, int64, int64)
}

type progressWriter struct {
	writer  io.Writer
	written int64
	total   int64
	last    time.Time
	report  func(int64, int64)
}

func (w *progressWriter) Write(data []byte) (int, error) {
	n, err := w.writer.Write(data)
	w.written += int64(n)
	if time.Since(w.last) >= 150*time.Millisecond {
		w.report(w.written, w.total)
		w.last = time.Now()
	}
	return n, err
}

func NewService(
	catalog *storage.Catalog,
	mediaDir string,
	tube *innertube.Client,
	saavn *jiosaavn.Client,
	gaana *gaana.Client,
	spotifyClient *spotify.Client,
	lyricsService *lyrics.Service,
	streamCache *cache.StreamCache,
) *Service {
	offlineDir := filepath.Join(mediaDir, "offline")
	_ = os.MkdirAll(offlineDir, 0755)

	return &Service{
		catalog:       catalog,
		mediaDir:      mediaDir,
		offlineDir:    offlineDir,
		tube:          tube,
		saavn:         saavn,
		gaana:         gaana,
		spotify:       spotifyClient,
		lyricsService: lyricsService,
		streamCache:   streamCache,
		httpClient: &http.Client{
			Timeout:       60 * time.Second,
			CheckRedirect: jiosaavn.CheckMediaRedirect,
		},
	}
}

func (s *Service) lockTrack(trackID string) func() {
	val, _ := s.trackLocks.LoadOrStore(trackID, &sync.Mutex{})
	mu := val.(*sync.Mutex)
	mu.Lock()
	return func() {
		mu.Unlock()
	}
}

func (s *Service) resolveStreamURL(trackID, title, artist string) (string, error) {
	if s.streamResolver != nil {
		return s.streamResolver(trackID, title, artist)
	}
	stream, hit := s.streamCache.Get(trackID)
	if !hit {
		var err error
		switch {
		case strings.HasPrefix(trackID, "saavn:"), strings.HasPrefix(trackID, "jiosaavn:"):
			stream, err = s.saavn.ResolveAudioStream(trackID)
		case strings.HasPrefix(trackID, "gaana:"):
			stream, err = s.gaana.ResolveAudioStream(trackID)
		case strings.HasPrefix(trackID, "spotify:"):
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			stream, err = s.spotify.ResolvePlaybackStream(ctx, trackID, s.tube, s.saavn, s.gaana)
		default:
			stream, err = s.tube.ResolveAudioStream(trackID)
		}
		if err != nil {
			return "", err
		}
		s.streamCache.Put(trackID, *stream)
	}
	if stream.IsHLS {
		return "", fmt.Errorf("this stream cannot be saved for offline playback")
	}
	return stream.URL, nil
}

func (s *Service) openStream(streamURL string) (*http.Response, error) {
	if s.streamOpener != nil {
		return s.streamOpener(streamURL)
	}
	req, err := http.NewRequest(http.MethodGet, streamURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36")
	return s.httpClient.Do(req)
}

func (s *Service) openDownload(trackID, title, artist, streamURL string) (*http.Response, error) {
	resp, err := s.openStream(streamURL)
	if err == nil && cache.StreamURLRejected(resp.StatusCode) {
		_ = resp.Body.Close()
		s.streamCache.Invalidate(trackID)
		streamURL, err = s.resolveStreamURL(trackID, title, artist)
		if err == nil {
			resp, err = s.openStream(streamURL)
		}
	}
	if err != nil {
		return nil, fmt.Errorf("audio stream request failed: %w", err)
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		_ = resp.Body.Close()
		if cache.StreamURLRejected(resp.StatusCode) {
			s.streamCache.Invalidate(trackID)
		}
		return nil, fmt.Errorf("audio stream source returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}

func sanitizeFileName(name string) string {
	invalidChars := regexp.MustCompile(`[\\/:*?"<>|]`)
	clean := invalidChars.ReplaceAllString(name, "_")
	clean = strings.TrimSpace(clean)
	if clean == "" {
		return "Track"
	}
	return clean
}

func detectAudioExtension(contentType string, leading []byte) string {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "audio/mpeg") || strings.Contains(ct, "audio/mp3") {
		return ".mp3"
	}
	if strings.Contains(ct, "audio/flac") {
		return ".flac"
	}
	if strings.Contains(ct, "audio/wav") || strings.Contains(ct, "audio/x-wav") {
		return ".wav"
	}
	if strings.Contains(ct, "audio/ogg") || strings.Contains(ct, "application/ogg") {
		return ".ogg"
	}
	if strings.Contains(ct, "audio/webm") || strings.Contains(ct, "video/webm") {
		return ".webm"
	}
	if strings.Contains(ct, "audio/mp4") || strings.Contains(ct, "audio/m4a") || strings.Contains(ct, "audio/aac") {
		return ".m4a"
	}

	if len(leading) >= 4 {
		if string(leading[:3]) == "ID3" || (leading[0] == 0xFF && (leading[1]&0xE0) == 0xE0) {
			return ".mp3"
		}
		if string(leading[:4]) == "fLaC" {
			return ".flac"
		}
		if string(leading[:4]) == "OggS" {
			return ".ogg"
		}
		if len(leading) >= 8 && string(leading[4:8]) == "ftyp" {
			return ".m4a"
		}
		if leading[0] == 0x1A && leading[1] == 0x45 && leading[2] == 0xDF && leading[3] == 0xA3 {
			return ".webm"
		}
	}

	return ".m4a"
}

func (s *Service) DownloadTrack(trackID, title, artist, album string, durationSec int) (*DownloadResult, error) {
	if strings.TrimSpace(trackID) == "" {
		return nil, fmt.Errorf("track_id is required")
	}

	unlock := s.lockTrack(trackID)
	defer unlock()

	if strings.TrimSpace(title) == "" {
		title = "Unknown Title"
	}
	if strings.TrimSpace(artist) == "" {
		artist = "Unknown Artist"
	}
	if strings.TrimSpace(album) == "" {
		album = "WiseWave Offline"
	}

	streamURL, err := s.resolveStreamURL(trackID, title, artist)
	if err != nil {
		return nil, err
	}

	if err := os.MkdirAll(s.offlineDir, 0755); err != nil {
		return nil, fmt.Errorf("cannot create offline directory: %w", err)
	}

	cleanArtist := sanitizeFileName(artist)
	cleanTitle := sanitizeFileName(title)
	cleanID := sanitizeFileName(trackID)
	baseName := fmt.Sprintf("%s - %s [%s]", cleanArtist, cleanTitle, cleanID)
	targetDir := s.offlineDir
	if s.perSongFolders {
		baseName = strings.TrimRight(fmt.Sprintf("%s - %s", cleanTitle, cleanArtist), ". ")
		if len([]rune(baseName)) > 120 {
			baseName = strings.TrimRight(string([]rune(baseName)[:120]), ". ")
		}
		for number := 1; ; number++ {
			folder := baseName
			if number > 1 {
				folder = fmt.Sprintf("%s (%d)", baseName, number)
			}
			targetDir = filepath.Join(s.offlineDir, folder)
			if err := os.Mkdir(targetDir, 0755); err == nil {
				break
			} else if !os.IsExist(err) {
				return nil, fmt.Errorf("cannot create song directory: %w", err)
			}
		}
		defer os.Remove(targetDir)
	}

	resp, err := s.openDownload(trackID, title, artist, streamURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	peekBuf := make([]byte, 512)
	source := innertube.WrapIfSABR(resp)
	n, _ := io.ReadFull(source, peekBuf)
	leadingBytes := peekBuf[:n]
	ext := detectAudioExtension(resp.Header.Get("Content-Type"), leadingBytes)

	audioFileName := baseName + ext
	audioFilePath := filepath.Join(targetDir, audioFileName)
	tempAudioFilePath := filepath.Join(targetDir, fmt.Sprintf(".tmp_%s_%d%s", cleanID, time.Now().UnixNano(), ext))

	outFile, err := os.Create(tempAudioFilePath)
	if err != nil {
		return nil, fmt.Errorf("cannot create temporary audio file: %w", err)
	}

	var copiedBytes int64
	total := resp.ContentLength
	if source != resp.Body || resp.StatusCode == http.StatusPartialContent {
		total = 0
	}
	var output io.Writer = outFile
	var progress *progressWriter
	if s.onProgress != nil {
		progress = &progressWriter{writer: outFile, total: total, report: func(done, total int64) { s.onProgress(trackID, done, total) }}
		output = progress
		progress.report(0, total)
	}
	if n > 0 {
		written, err := output.Write(leadingBytes)
		if err != nil {
			outFile.Close()
			_ = os.Remove(tempAudioFilePath)
			return nil, fmt.Errorf("failed to write initial audio buffer: %w", err)
		}
		copiedBytes += int64(written)
	}

	restCopied, err := io.Copy(output, source)
	outFile.Close()
	if err != nil {
		_ = os.Remove(tempAudioFilePath)
		return nil, fmt.Errorf("audio download interrupted: %w", err)
	}
	copiedBytes += restCopied
	if progress != nil && err == nil {
		progress.report(progress.written, progress.total)
	}
	if resp.ContentLength > 0 && copiedBytes != resp.ContentLength && source == resp.Body {
		_ = os.Remove(tempAudioFilePath)
		return nil, fmt.Errorf("audio download is incomplete")
	}

	if copiedBytes < 1024 {
		_ = os.Remove(tempAudioFilePath)
		return nil, fmt.Errorf("downloaded audio file too small or incomplete (%d bytes)", copiedBytes)
	}

	if err := os.Rename(tempAudioFilePath, audioFilePath); err != nil {
		_ = os.Remove(tempAudioFilePath)
		return nil, fmt.Errorf("failed to finalize audio file: %w", err)
	}

	result := &DownloadResult{
		TrackID:       trackID,
		Title:         title,
		Artist:        artist,
		Album:         album,
		AudioFilePath: audioFilePath,
		FileSizeBytes: copiedBytes,
	}

	meta := lyrics.TrackMeta{
		Title:           title,
		Artist:          artist,
		Album:           album,
		DurationSeconds: durationSec,
		DurationMs:      int64(durationSec * 1000),
	}

	doc, errLyrics := s.lyricsService.FetchDocument(meta)
	if errLyrics == nil && doc != nil {
		lrcContent := doc.SyncedLyrics
		if strings.TrimSpace(lrcContent) == "" && len(doc.Lines) > 0 {
			lrcContent = lyrics.BuildSyncedLrc(doc.Lines)
		}
		if strings.TrimSpace(lrcContent) == "" && strings.TrimSpace(doc.PlainLyrics) != "" {
			lrcContent = doc.PlainLyrics
		}

		if strings.TrimSpace(lrcContent) != "" {
			lrcFileName := baseName + ".lrc"
			lrcFilePath := filepath.Join(targetDir, lrcFileName)
			tempLrcPath := filepath.Join(targetDir, fmt.Sprintf(".tmp_%s_%d.lrc", cleanID, time.Now().UnixNano()))
			if errW := os.WriteFile(tempLrcPath, []byte(lrcContent), 0644); errW == nil {
				if errRen := os.Rename(tempLrcPath, lrcFilePath); errRen == nil {
					result.LyricsFilePath = lrcFilePath
					result.HasSyncedLrc = doc.SyncedLyrics != "" || len(doc.Lines) > 0
				} else {
					_ = os.Remove(tempLrcPath)
				}
			}
		}

		if doc.Type == "syllable" || len(doc.Lines) > 0 {
			ttmlContent := lyrics.GenerateTtml(title, artist, doc.Lines)
			if strings.TrimSpace(ttmlContent) != "" {
				ttmlFileName := baseName + ".ttml"
				ttmlFilePath := filepath.Join(targetDir, ttmlFileName)
				tempTtmlPath := filepath.Join(targetDir, fmt.Sprintf(".tmp_%s_%d.ttml", cleanID, time.Now().UnixNano()))
				if errT := os.WriteFile(tempTtmlPath, []byte(ttmlContent), 0644); errT == nil {
					if errRen := os.Rename(tempTtmlPath, ttmlFilePath); errRen == nil {
						result.TtmlFilePath = ttmlFilePath
						result.HasTtmlSyllable = true
					} else {
						_ = os.Remove(tempTtmlPath)
					}
				}
			}
		}
	}

	if s.catalog != nil {
		s.catalog.Rescan()
	}

	return result, nil
}

func (s *Service) ListOfflineTracks() ([]OfflineTrack, error) {
	entries, err := os.ReadDir(s.offlineDir)
	if err != nil {
		if os.IsNotExist(err) {
			return []OfflineTrack{}, nil
		}
		return nil, err
	}

	var tracks []OfflineTrack
	audioExts := map[string]bool{
		".m4a":  true,
		".mp3":  true,
		".flac": true,
		".wav":  true,
		".ogg":  true,
		".aac":  true,
		".webm": true,
		".opus": true,
	}

	idExtractRegex := regexp.MustCompile(`\[([A-Za-z0-9_-]+)\]$`)

	type offlineEntry struct {
		directory string
		entry     os.DirEntry
	}
	var files []offlineEntry
	for _, entry := range entries {
		if entry.IsDir() && s.perSongFolders {
			directory := filepath.Join(s.offlineDir, entry.Name())
			children, err := os.ReadDir(directory)
			if err != nil {
				return nil, err
			}
			for _, child := range children {
				files = append(files, offlineEntry{directory, child})
			}
		} else {
			files = append(files, offlineEntry{s.offlineDir, entry})
		}
	}
	for _, item := range files {
		entry, directory := item.entry, item.directory
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".tmp_") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if !audioExts[ext] {
			continue
		}

		baseName := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		fullAudioPath := filepath.Join(directory, entry.Name())
		info, err := entry.Info()
		if err != nil {
			continue
		}

		title := baseName
		artist := "Unknown Artist"
		trackID := baseName

		if match := idExtractRegex.FindStringSubmatch(baseName); len(match) == 2 {
			trackID = match[1]
			cleanBase := strings.TrimSpace(strings.TrimSuffix(baseName, match[0]))
			if parts := strings.SplitN(cleanBase, " - ", 2); len(parts) == 2 {
				artist = strings.TrimSpace(parts[0])
				title = strings.TrimSpace(parts[1])
			} else {
				title = cleanBase
			}
		} else if parts := strings.SplitN(baseName, " - ", 2); len(parts) == 2 {
			artist = strings.TrimSpace(parts[0])
			title = strings.TrimSpace(parts[1])
		}

		lrcPath := filepath.Join(directory, baseName+".lrc")
		hasLyrics := false
		if _, err := os.Stat(lrcPath); err == nil {
			hasLyrics = true
		} else {
			lrcPath = ""
		}

		ttmlPath := filepath.Join(directory, baseName+".ttml")
		hasTtml := false
		if _, err := os.Stat(ttmlPath); err == nil {
			hasTtml = true
		} else {
			ttmlPath = ""
		}

		track := OfflineTrack{
			ID:             trackID,
			Title:          title,
			Artist:         artist,
			Album:          "WiseWave Offline",
			AudioFileName:  entry.Name(),
			AudioFilePath:  fullAudioPath,
			LyricsFilePath: lrcPath,
			TtmlFilePath:   ttmlPath,
			FileSizeBytes:  info.Size(),
			HasLyrics:      hasLyrics,
			HasTtml:        hasTtml,
			ModifiedAt:     info.ModTime().UnixMilli(),
		}
		if data, err := os.ReadFile(fullAudioPath + ".json"); err == nil {
			var metadata models.Track
			if json.Unmarshal(data, &metadata) == nil && metadata.ID != "" {
				track.ID = metadata.ID
				track.Title = metadata.Title
				track.Artist = metadata.Artist
				track.Album = metadata.Album
				track.Duration = metadata.Duration
				track.DurationSeconds = metadata.DurationSeconds
				track.AlbumArtURL = metadata.AlbumArtURL
				track.IsExplicit = metadata.IsExplicit
			}
		}
		tracks = append(tracks, track)
	}

	return tracks, nil
}

func (s *Service) SetStreamResolver(resolve func(string, string, string) (string, error)) {
	s.streamResolver = resolve
}

func (s *Service) SetPerSongFolders(enabled bool) { s.perSongFolders = enabled }

func (s *Service) SetProgressCallback(callback func(string, int64, int64)) { s.onProgress = callback }

func (s *Service) DeleteOfflineTrack(id string) error {
	unlock := s.lockTrack(id)
	defer unlock()
	tracks, err := s.ListOfflineTracks()
	if err != nil {
		return err
	}
	found := false
	for _, track := range tracks {
		if track.ID != id {
			continue
		}
		found = true
		name := track.AudioFileName
		if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, `/\:`) {
			return fmt.Errorf("invalid downloaded file name")
		}
		base := strings.TrimSuffix(name, filepath.Ext(name))
		directory := filepath.Dir(track.AudioFilePath)
		relative, err := filepath.Rel(s.offlineDir, directory)
		if err != nil || (relative != "." && (filepath.Base(relative) != relative || strings.ContainsAny(relative, `/\:`) || relative == "..")) {
			return fmt.Errorf("invalid downloaded file directory")
		}
		for _, file := range []string{name, name + ".json", base + ".lrc", base + ".ttml"} {
			if err := os.Remove(filepath.Join(directory, file)); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove downloaded file: %w", err)
			}
		}
		if relative != "." {
			_ = os.Remove(directory)
		}
	}
	if !found {
		return fmt.Errorf("downloaded track not found")
	}
	return nil
}

func (s *Service) SetStreamOpener(open func(string) (*http.Response, error)) {
	s.streamOpener = open
}

func (s *Service) DownloadWithMetadata(track models.Track) (*DownloadResult, error) {
	track.StreamURL = ""
	result, err := s.DownloadTrack(track.ID, track.Title, track.Artist, track.Album, track.DurationSeconds)
	if err != nil {
		return nil, err
	}
	data, err := json.Marshal(track)
	if err != nil {
		return nil, err
	}
	metadataPath := result.AudioFilePath + ".json"
	temporary, err := os.CreateTemp(filepath.Dir(result.AudioFilePath), ".tmp_metadata_*")
	if err != nil {
		return nil, err
	}
	defer os.Remove(temporary.Name())
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return nil, err
	}
	if err := temporary.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(temporary.Name(), metadataPath); err != nil {
		return nil, err
	}
	return result, nil
}

func (s *Service) GetOfflineAudioFile(trackID string) (string, string, error) {
	tracks, err := s.ListOfflineTracks()
	if err != nil {
		return "", "", err
	}

	cleanID := strings.TrimSpace(trackID)
	for _, t := range tracks {
		if t.ID == cleanID || strings.EqualFold(t.AudioFileName, cleanID) || strings.Contains(t.AudioFileName, "["+cleanID+"]") {
			return t.AudioFilePath, t.AudioFileName, nil
		}
	}

	return "", "", fmt.Errorf("offline audio file not found")
}

func (s *Service) GetOfflineLyricsFile(trackID string) (string, string, error) {
	tracks, err := s.ListOfflineTracks()
	if err != nil {
		return "", "", err
	}

	cleanID := strings.TrimSpace(trackID)
	for _, t := range tracks {
		if t.ID == cleanID || strings.EqualFold(t.AudioFileName, cleanID) || strings.Contains(t.AudioFileName, "["+cleanID+"]") {
			if t.LyricsFilePath != "" {
				return t.LyricsFilePath, filepath.Base(t.LyricsFilePath), nil
			}
			return "", "", fmt.Errorf("no lyrics file found for this track")
		}
	}

	return "", "", fmt.Errorf("track not found")
}

func (s *Service) StreamZipBundle(trackID string, w io.Writer) (string, error) {
	tracks, err := s.ListOfflineTracks()
	if err != nil {
		return "", err
	}

	var matched *OfflineTrack
	for _, t := range tracks {
		if t.ID == trackID || strings.EqualFold(t.AudioFileName, trackID) {
			matched = &t
			break
		}
	}

	if matched == nil {
		return "", fmt.Errorf("track not found in offline library")
	}

	zipWriter := zip.NewWriter(w)
	defer zipWriter.Close()

	audioFile, err := os.Open(matched.AudioFilePath)
	if err != nil {
		return "", fmt.Errorf("cannot open audio file: %w", err)
	}
	defer audioFile.Close()

	audioZipEntry, err := zipWriter.Create(matched.AudioFileName)
	if err != nil {
		return "", fmt.Errorf("cannot create zip audio entry: %w", err)
	}
	if _, err := io.Copy(audioZipEntry, audioFile); err != nil {
		return "", fmt.Errorf("cannot write audio into zip: %w", err)
	}

	if matched.LyricsFilePath != "" {
		if lrcFile, err := os.Open(matched.LyricsFilePath); err == nil {
			defer lrcFile.Close()
			if lrcZipEntry, err := zipWriter.Create(filepath.Base(matched.LyricsFilePath)); err == nil {
				_, _ = io.Copy(lrcZipEntry, lrcFile)
			}
		}
	}

	if matched.TtmlFilePath != "" {
		if ttmlFile, err := os.Open(matched.TtmlFilePath); err == nil {
			defer ttmlFile.Close()
			if ttmlZipEntry, err := zipWriter.Create(filepath.Base(matched.TtmlFilePath)); err == nil {
				_, _ = io.Copy(ttmlZipEntry, ttmlFile)
			}
		}
	}

	bundleFileName := matched.ID + ".zip"
	return bundleFileName, nil
}

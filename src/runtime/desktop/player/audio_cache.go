package player

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"wisewave-runtime/internal/innertube"
)

const audioCacheLimit int64 = 1 << 30
const audioCacheHeader = 56

type cachedAudio struct {
	file     *os.File
	size     int64
	bitrate  int
	duration time.Duration
}

type CachedSong struct {
	ID      string `json:"id"`
	Size    int64  `json:"size"`
	Title   string `json:"title"`
	Artist  string `json:"artist"`
	Artwork string `json:"artwork"`
}

const cachedSongDetailsLimit = 16 << 10

type CacheClearProgress struct {
	Completed int    `json:"completed"`
	Total     int    `json:"total"`
	DeletedID string `json:"deleted_id"`
	Failed    int    `json:"failed"`
}

var CacheClearProgressChanged = mygo.NewEvent[CacheClearProgress]("cache-clear-progress-changed")

func (p *Playback) ClearCachedSongs() (CacheClearProgress, error) {
	if p.audioCache == nil {
		return CacheClearProgress{}, errors.New("audio cache unavailable")
	}
	c := p.audioCache
	audioCacheMu.Lock()
	defer audioCacheMu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return CacheClearProgress{}, err
	}
	cacheGeneration.Add(1)
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if id := strings.TrimSuffix(name, ".wwmeta"); id != name && videoID.MatchString(id) && !entry.IsDir() {
			names = append(names, name)
			continue
		}
		if cacheTemporary(name) || strings.HasSuffix(name, ".wwchunk") {
			if !entry.IsDir() {
				names = append(names, name)
			}
			continue
		}
		id := strings.TrimSuffix(name, ".wwaudio")
		if name == id || !videoID.MatchString(id) || entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		names = append(names, name)
	}
	progress := CacheClearProgress{Total: len(names)}
	_ = CacheClearProgressChanged.Broadcast(progress)
	failedAudio := make(map[string]bool)
	for _, name := range names {
		progress.DeletedID = ""
		if !failedAudio[strings.TrimSuffix(name, ".wwmeta")] {
			id, audio := strings.CutSuffix(name, ".wwaudio")
			if err := os.Remove(filepath.Join(c.dir, name)); err != nil && !errors.Is(err, fs.ErrNotExist) {
				log.Printf("remove cached audio: %v", err)
				progress.Failed++
				if audio {
					failedAudio[id] = true
				}
			} else if audio {
				progress.DeletedID = id
			}
		}
		progress.Completed++
		_ = CacheClearProgressChanged.Broadcast(progress)
	}
	return progress, nil
}

func (p *Playback) ListCachedSongs() ([]CachedSong, error) {
	return p.listCachedSongs(true)
}

func (p *Playback) CachedSongCount() (int, error) {
	songs, err := p.listCachedSongs(false)
	return len(songs), err
}

func (p *Playback) listCachedSongs(includeDetails bool) ([]CachedSong, error) {
	if p.audioCache == nil {
		return nil, errors.New("audio cache unavailable")
	}
	c := p.audioCache
	audioCacheMu.Lock()
	defer audioCacheMu.Unlock()
	entries, err := os.ReadDir(c.dir)
	if err != nil {
		return nil, err
	}
	songs := make([]CachedSong, 0, len(entries))
	for _, entry := range entries {
		id := strings.TrimSuffix(entry.Name(), ".wwaudio")
		if id == entry.Name() || !videoID.MatchString(id) || entry.IsDir() {
			continue
		}
		entryAudio, err := c.openEntry(id, false)
		if err != nil || entryAudio == nil {
			continue
		}
		_ = entryAudio.file.Close()
		var song CachedSong
		if includeDetails {
			song = c.readDetails(id)
		}
		song.ID, song.Size = id, entryAudio.size+audioCacheHeader
		songs = append(songs, song)
	}
	sort.Slice(songs, func(i, j int) bool { return songs[i].ID < songs[j].ID })
	return songs, nil
}

var audioCacheMu sync.Mutex
var cacheGeneration atomic.Uint64
var invalidAudioEntry = errors.New("invalid cached audio")

type audioCache struct {
	dir   string
	limit int64
}

func newAudioCache() (*audioCache, error) {
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, err
	}
	dir := filepath.Join(root, "WiseWave", "audio")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	return &audioCache{dir: dir, limit: audioCacheLimit}, nil
}

func (c *audioCache) get(id string) (*cachedAudio, error) {
	if !videoID.MatchString(id) {
		return nil, errors.New("invalid audio cache key")
	}
	audioCacheMu.Lock()
	defer audioCacheMu.Unlock()
	entry, err := c.openEntry(id, true)
	if err == nil && entry != nil {
		now := time.Now()
		if err := os.Chtimes(filepath.Join(c.dir, id+".wwaudio"), now, now); err != nil {
			log.Printf("update audio cache age for %s: %v", id, err)
		}
	}
	return entry, err
}

func (c *audioCache) openEntry(id string, verify bool) (*cachedAudio, error) {
	path := filepath.Join(c.dir, id+".wwaudio")
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() <= audioCacheHeader || info.Size() > c.limit {
		return nil, fmt.Errorf("%w: size", invalidAudioEntry)
	}
	file, err := openLocalAudio(path)
	if err != nil {
		return nil, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = file.Close()
		}
	}()
	var header [audioCacheHeader]byte
	if _, err := io.ReadFull(file, header[:]); err != nil {
		return nil, err
	}
	if string(header[:4]) != "WWA1" {
		return nil, fmt.Errorf("%w: header", invalidAudioEntry)
	}
	bitrate := binary.LittleEndian.Uint32(header[4:8])
	duration := binary.LittleEndian.Uint64(header[8:16])
	length := info.Size() - audioCacheHeader
	if uint64(length) != binary.LittleEndian.Uint64(header[16:24]) || bitrate == 0 || duration == 0 || duration > uint64((24*time.Hour)/time.Millisecond) {
		return nil, fmt.Errorf("%w: metadata", invalidAudioEntry)
	}
	if verify {
		digest := sha256.New()
		if _, err := io.CopyN(digest, file, length); err != nil {
			return nil, err
		}
		if !bytes.Equal(header[24:], digest.Sum(nil)) {
			return nil, fmt.Errorf("%w: checksum mismatch", invalidAudioEntry)
		}
	}
	keep = true
	return &cachedAudio{file: file, size: length, bitrate: int(bitrate), duration: time.Duration(duration) * time.Millisecond}, nil
}

func (c *audioCache) readDetails(id string) CachedSong {
	path := filepath.Join(c.dir, id+".wwmeta")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > cachedSongDetailsLimit {
		return CachedSong{}
	}
	data, err := os.ReadFile(path)
	var song CachedSong
	if err != nil || json.Unmarshal(data, &song) != nil {
		return CachedSong{}
	}
	return song
}

func (c *audioCache) writeDetails(id string, song CachedSong) {
	if strings.TrimSpace(song.Title) == "" {
		return
	}
	existing := c.readDetails(id)
	details := existing
	details.ID = id
	if details.Title == "" {
		details.Title = song.Title
	}
	if details.Artist == "" {
		details.Artist = song.Artist
	}
	if details.Artwork == "" {
		details.Artwork = song.Artwork
	}
	if details == existing {
		return
	}
	data, err := json.Marshal(details)
	if err != nil || len(data) > cachedSongDetailsLimit {
		return
	}
	if err := reserveCacheSpace(c.dir, id+".wwmeta", int64(len(data)), c.limit, false); err != nil {
		return
	}
	file, err := os.CreateTemp(c.dir, ".audio-*.part")
	if err != nil {
		return
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	_, err = file.Write(data)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Rename(tmp, filepath.Join(c.dir, id+".wwmeta"))
	}
	if err != nil {
		log.Printf("write cached song details for %s: %v", id, err)
	}
}

func (c *audioCache) rememberDetails(id string, song CachedSong) int64 {
	if !videoID.MatchString(id) || strings.TrimSpace(song.Title) == "" {
		return 0
	}
	audioCacheMu.Lock()
	defer audioCacheMu.Unlock()
	if info, err := os.Lstat(filepath.Join(c.dir, id+".wwaudio")); err == nil && info.Mode().IsRegular() {
		c.writeDetails(id, song)
		return info.Size()
	}
	return 0
}

func (p *Playback) ResolveCachedSong(id string) (*CachedSong, error) {
	if !videoID.MatchString(id) || p.audioCache == nil {
		return nil, nil
	}
	c := p.audioCache
	audioCacheMu.Lock()
	info, cacheErr := os.Lstat(filepath.Join(c.dir, id+".wwaudio"))
	existing := c.readDetails(id)
	audioCacheMu.Unlock()
	if cacheErr != nil || !info.Mode().IsRegular() {
		return nil, nil
	}
	if existing.Title != "" {
		existing.ID, existing.Size = id, info.Size()
		return &existing, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	result, err := p.music.client.MusicClient.GetUpNext(ctx, innertube.UpNextOptions{VideoID: id})
	if err != nil {
		return nil, err
	}
	for _, item := range result.Items {
		if item.VideoID == id && item.Title != "" {
			artist := item.Artists
			if artist == "" {
				artist = item.Artist
			}
			song := CachedSong{ID: id, Title: item.Title, Artist: artist, Artwork: item.Thumbnail}
			song.Size = c.rememberDetails(id, song)
			if song.Size == 0 {
				return nil, nil
			}
			return &song, nil
		}
	}
	return nil, nil
}

func (c *audioCache) remove(id string) error {
	if !videoID.MatchString(id) {
		return errors.New("invalid audio cache key")
	}
	audioCacheMu.Lock()
	defer audioCacheMu.Unlock()
	err := os.Remove(filepath.Join(c.dir, id+".wwaudio"))
	if err == nil || errors.Is(err, fs.ErrNotExist) {
		_ = os.Remove(filepath.Join(c.dir, id+".wwmeta"))
		return nil
	}
	return err
}

func (c *audioCache) put(id string, data []byte, bitrate int, duration time.Duration, song CachedSong, generation uint64) error {
	if !videoID.MatchString(id) {
		return errors.New("invalid audio cache key")
	}
	if len(data) == 0 || int64(len(data))+audioCacheHeader > c.limit || bitrate <= 0 || uint64(bitrate) > 1<<32-1 || duration.Milliseconds() <= 0 || duration > 24*time.Hour {
		return errors.New("invalid audio cache entry")
	}
	audioCacheMu.Lock()
	defer audioCacheMu.Unlock()
	path := filepath.Join(c.dir, id+".wwaudio")
	if generation != cacheGeneration.Load() {
		return nil
	}
	existing, err := c.openEntry(id, true)
	if err != nil && !errors.Is(err, invalidAudioEntry) {
		return err
	}
	if existing != nil {
		_ = existing.file.Close()
		if existing.bitrate >= bitrate {
			c.writeDetails(id, song)
			return nil
		}
	}
	if err := reserveCacheSpace(c.dir, id+".wwaudio", int64(len(data))+audioCacheHeader, c.limit, true); err != nil {
		return err
	}
	file, err := os.CreateTemp(c.dir, ".audio-*.tmp")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)
	header := make([]byte, audioCacheHeader)
	copy(header, "WWA1")
	binary.LittleEndian.PutUint32(header[4:8], uint32(bitrate))
	binary.LittleEndian.PutUint64(header[8:16], uint64(duration.Milliseconds()))
	binary.LittleEndian.PutUint64(header[16:24], uint64(len(data)))
	digest := sha256.Sum256(data)
	copy(header[24:56], digest[:])
	if _, err = file.Write(header); err == nil {
		_, err = file.Write(data)
	}
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	c.writeDetails(id, song)
	return nil
}

func cacheTemporary(name string) bool {
	return strings.HasPrefix(name, ".audio-") && (strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".tmp")) || strings.HasPrefix(name, ".range-") && strings.HasSuffix(name, ".tmp")
}

func reserveCacheSpace(dir, target string, incoming, limit int64, evict bool) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var total int64
	var candidates []os.FileInfo
	metadata := make(map[string]int64)
	for _, entry := range entries {
		name := entry.Name()
		if name == target || entry.IsDir() {
			continue
		}
		ext := filepath.Ext(name)
		id := strings.TrimSuffix(name, ext)
		temp := cacheTemporary(name)
		if !temp && ext != ".wwchunk" && !((ext == ".wwaudio" || ext == ".wwmeta") && videoID.MatchString(id)) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			continue
		}
		if temp || ext == ".wwmeta" && id+".wwaudio" != target && !hasCachedFile(dir, id) {
			if os.Remove(filepath.Join(dir, name)) != nil {
				total += info.Size()
			}
			continue
		}
		total += info.Size()
		if ext == ".wwmeta" {
			metadata[id] = info.Size()
			continue
		}
		if evict {
			candidates = append(candidates, info)
		}
	}
	if total+incoming <= limit {
		return nil
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].ModTime().Before(candidates[j].ModTime()) })
	for _, file := range candidates {
		if os.Remove(filepath.Join(dir, file.Name())) != nil {
			continue
		}
		total -= file.Size()
		if id, ok := strings.CutSuffix(file.Name(), ".wwaudio"); ok && metadata[id] > 0 {
			if os.Remove(filepath.Join(dir, id+".wwmeta")) == nil {
				total -= metadata[id]
			}
		}
		if total+incoming <= limit {
			return nil
		}
	}
	return errors.New("audio cache is full")
}

func hasCachedFile(dir, id string) bool {
	info, err := os.Lstat(filepath.Join(dir, id+".wwaudio"))
	return err == nil && info.Mode().IsRegular() || err != nil && !errors.Is(err, fs.ErrNotExist)
}

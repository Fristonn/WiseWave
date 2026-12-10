package reports

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
)

const reportLimit = 50

var reportName = regexp.MustCompile("^error-[0-9]{8}T[0-9]{6}\\.[0-9]{9}Z-[0-9a-f]+\\.json$")
var publicTrackID = regexp.MustCompile("^(?:[A-Za-z0-9_-]{11}|(?:saavn|jiosaavn|gaana):[A-Za-z0-9_-]{1,100})$")
var privateText = regexp.MustCompile("(?i)https?://|(?:[a-z]:)?[\\\\/]{2}|[a-z]:[\\\\/]|(?:token|cookie|authorization)[=:]|[\\w.+-]+@[\\w.-]+\\.[a-z]{2,}")

type Song struct {
	ID       string `json:"id"`
	Title    string `json:"title,omitempty"`
	Artist   string `json:"artist,omitempty"`
	Provider string `json:"provider"`
}

type Playback struct {
	PositionSeconds float64 `json:"position_seconds"`
	DurationSeconds float64 `json:"duration_seconds,omitempty"`
	Codec           string  `json:"codec,omitempty"`
	Bitrate         int     `json:"bitrate_bps,omitempty"`
}

type Event struct {
	Source   string    `json:"source"`
	Code     string    `json:"code"`
	Message  string    `json:"message,omitempty"`
	Cause    string    `json:"cause,omitempty"`
	Song     *Song     `json:"song,omitempty"`
	Playback *Playback `json:"playback,omitempty"`
}

type systemInfo struct {
	OS          string `json:"os"`
	OSVersion   string `json:"os_version,omitempty"`
	Arch        string `json:"arch"`
	LogicalCPUs int    `json:"logical_cpus"`
	MemoryMiB   uint64 `json:"memory_mib,omitempty"`
}

type entry struct {
	at    time.Time
	event Event
}

type Recorder struct {
	version      string
	dev          bool
	trackDetails atomic.Bool
	queue        chan entry
}

func New(version string, dev bool) *Recorder {
	if version == "" {
		version = "unknown"
	}
	r := &Recorder{version: version, dev: dev, queue: make(chan entry, 24)}
	go r.writeReports()
	return r
}

func (r *Recorder) AllowTrackDetails(allow bool) {
	r.trackDetails.Store(allow)
}

func reportFolder() (string, error) {
	local, err := os.UserCacheDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(local, "WiseWave", "error-logs")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return "", errors.New("error logs folder is unavailable")
	}
	return dir, nil
}

func Folder() (string, error) {
	return reportFolder()
}

func cleanSong(s *Song) *Song {
	if s == nil || !publicTrackID.MatchString(s.ID) {
		return nil
	}
	value := *s
	value.Provider, _, _ = strings.Cut(s.ID, ":")
	if value.Provider == s.ID {
		value.Provider = "youtube"
	}
	value.Title, value.Artist = cleanMetadata(s.Title), cleanMetadata(s.Artist)
	return &value
}

func cleanMetadata(value string) string {
	value = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, value))
	if privateText.MatchString(value) {
		return ""
	}
	runes := []rune(value)
	return string(runes[:min(len(runes), 180)])
}

func seconds(value float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0
	}
	return math.Round(min(value, 86400)*1000) / 1000
}

func (r *Recorder) Add(event Event) {
	if r == nil {
		return
	}
	if !r.trackDetails.Load() {
		event.Song = nil
	} else {
		event.Song = cleanSong(event.Song)
	}
	if event.Playback != nil {
		values := *event.Playback
		values.PositionSeconds, values.DurationSeconds = seconds(values.PositionSeconds), seconds(values.DurationSeconds)
		event.Playback = &values
	}
	select {
	case r.queue <- entry{at: time.Now(), event: event}:
	default:
	}
}

func (r *Recorder) writeReports() {
	info := systemInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, LogicalCPUs: runtime.NumCPU()}
	addPlatformInfo(&info)
	recent := make(map[string]time.Time)
	for next := range r.queue {
		for key, at := range recent {
			if next.at.Sub(at) >= 5*time.Second {
				delete(recent, key)
			}
		}
		event := next.event
		if !r.trackDetails.Load() {
			event.Song = nil
		}
		key := event.Source + "/" + event.Code
		if event.Song != nil {
			key += "/" + event.Song.ID
		}
		if len(recent) >= reportLimit || !recent[key].IsZero() {
			continue
		}
		dir, err := reportFolder()
		if err != nil {
			continue
		}
		var report = struct {
			SchemaVersion int        `json:"schema_version"`
			OccurredAt    time.Time  `json:"occurred_at"`
			AppVersion    string     `json:"app_version"`
			Development   bool       `json:"development"`
			PC            systemInfo `json:"pc"`
			Error         Event      `json:"error"`
		}{1, next.at, r.version, r.dev, info, event}
		if writeReport(dir, next.at, report) == nil {
			recent[key] = next.at
			pruneReports(dir)
		}
	}
}

func writeReport(dir string, at time.Time, report any) error {
	file, err := os.CreateTemp(dir, ".error-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	enc := json.NewEncoder(file)
	enc.SetIndent("", "  ")
	encodeErr := enc.Encode(report)
	if err := errors.Join(encodeErr, file.Close()); err != nil {
		return err
	}
	name := fmt.Sprintf("error-%s-%x.json", at.UTC().Format("20060102T150405.000000000Z"), filepath.Base(temp)[len(".error-"):])
	return os.Rename(temp, filepath.Join(dir, name))
}

func pruneReports(dir string) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	names := make([]string, 0, len(files))
	for _, file := range files {
		if file.Type().IsRegular() && reportName.MatchString(file.Name()) {
			names = append(names, file.Name())
		}
	}
	for _, name := range names[:max(0, len(names)-reportLimit)] {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

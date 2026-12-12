package reports

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

const (
	reportLimit               = 50
	reportMaxAge              = 30 * 24 * time.Hour
	reportMaxBytes      int64 = 100_000_000
	reportSweepInterval       = 24 * time.Hour
	reportReadLimit           = 64 << 10
	reportTimestamp           = "20060102T150405.000000000Z"
)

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

type SystemInfo struct {
	OS          string `json:"os"`
	OSVersion   string `json:"os_version,omitempty"`
	Arch        string `json:"arch"`
	LogicalCPUs int    `json:"logical_cpus"`
	MemoryMiB   uint64 `json:"memory_mib,omitempty"`
}

type Report struct {
	ID            string     `json:"id,omitempty"`
	SchemaVersion int        `json:"schema_version"`
	OccurredAt    string     `json:"occurred_at"`
	AppVersion    string     `json:"app_version"`
	Development   bool       `json:"development"`
	PC            SystemInfo `json:"pc"`
	Error         Event      `json:"error"`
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
	pruneStoredReports()
	sweep := time.NewTicker(reportSweepInterval)
	defer sweep.Stop()
	info := SystemInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, LogicalCPUs: runtime.NumCPU()}
	addPlatformInfo(&info)
	recent := make(map[string]time.Time)
	for {
		var next entry
		select {
		case <-sweep.C:
			pruneStoredReports()
			continue
		case queued, ok := <-r.queue:
			if !ok {
				return
			}
			next = queued
		}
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
		report := Report{SchemaVersion: 1, OccurredAt: next.at.Format(time.RFC3339Nano),
			AppVersion: r.version, Development: r.dev, PC: info, Error: event}
		if writeReport(dir, next.at, report) == nil {
			recent[key] = next.at
			pruneReports(dir, time.Now())
		}
	}
}

func writeReport(dir string, at time.Time, report Report) error {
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
	name := fmt.Sprintf("error-%s-%x.json", at.UTC().Format(reportTimestamp), filepath.Base(temp)[len(".error-"):])
	return os.Rename(temp, filepath.Join(dir, name))
}

func pruneStoredReports() {
	if dir, err := reportFolder(); err == nil {
		pruneReports(dir, time.Now())
	}
}

func pruneReports(dir string, now time.Time) {
	reports, err := storedReports(dir)
	if err != nil {
		return
	}
	var totalBytes int64
	for _, report := range reports {
		totalBytes += report.Size()
	}

	cutoff := reportCutoff(now)
	remaining := len(reports)
	for _, report := range reports {
		if report.Name() >= cutoff && totalBytes <= reportMaxBytes && remaining <= reportLimit {
			break
		}
		if err := os.Remove(filepath.Join(dir, report.Name())); err == nil || errors.Is(err, os.ErrNotExist) {
			totalBytes -= report.Size()
			remaining--
		}
	}
}

func reportCutoff(now time.Time) string {
	return "error-" + now.Add(-reportMaxAge).UTC().Format(reportTimestamp) + "-"
}

func storedReports(dir string) ([]os.FileInfo, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	reports := make([]os.FileInfo, 0, len(files))
	for _, file := range files {
		if !reportName.MatchString(file.Name()) {
			continue
		}
		if info, err := file.Info(); err == nil && info.Mode().IsRegular() {
			reports = append(reports, info)
		}
	}
	return reports, nil
}

func List() ([]Report, error) {
	dir, err := reportFolder()
	if err != nil {
		return nil, err
	}
	files, err := storedReports(dir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	cutoff := reportCutoff(time.Now())
	result := make([]Report, 0, min(len(files), reportLimit))
	for i := len(files) - 1; i >= 0 && len(result) < reportLimit; i-- {
		if files[i].Name() < cutoff {
			break
		}
		if files[i].Size() <= reportReadLimit {
			if report, ok := readReport(root, files[i].Name()); ok {
				result = append(result, report)
			}
		}
	}
	return result, nil
}

func readReport(root *os.Root, name string) (Report, bool) {
	file, err := root.Open(name)
	if err != nil {
		return Report{}, false
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > reportReadLimit {
		return Report{}, false
	}
	data, err := io.ReadAll(io.LimitReader(file, reportReadLimit+1))
	var report Report
	if err != nil || len(data) > reportReadLimit || json.Unmarshal(data, &report) != nil || report.SchemaVersion != 1 || report.Error.Code == "" {
		return Report{}, false
	}
	if _, err := time.Parse(time.RFC3339Nano, report.OccurredAt); err != nil {
		return Report{}, false
	}
	report.ID = name
	return report, true
}

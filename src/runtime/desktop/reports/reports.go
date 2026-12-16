package reports

import (
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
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
	legacyTimestamp           = "20060102T150405.000000000Z"
	reportTimestamp           = "2006-01-02_15-04-05.000000000-0700"
)

var legacyReportName = regexp.MustCompile(`^error-([0-9]{8}T[0-9]{6}\.[0-9]{9}Z)-[0-9a-f]+\.json$`)
var reportName = regexp.MustCompile(`^error-([0-9]{4}-[0-9]{2}-[0-9]{2}_[0-9]{2}-[0-9]{2}-[0-9]{2}\.[0-9]{9}[+-][0-9]{4})_[a-z0-9-]{1,48}_[a-z0-9-]{1,48}_[0-9]+\.json$`)
var readableReportName = regexp.MustCompile(`^(App|Playback|Player|Library|Downloads|Search|Catalog|Lyrics|Accounts|Mini Player|Settings|Main Window) Error on [0-9]{2} [A-Z][a-z]{2} [0-9]{4} at (0[1-9]|1[0-2])\.[0-5][0-9](\.[0-5][0-9](\.[0-9]{9})?)? (AM|PM)\.json$`)
var publicTrackID = regexp.MustCompile("^(?:[A-Za-z0-9_-]{11}|(?:saavn|jiosaavn|gaana):[A-Za-z0-9_-]{1,100})$")
var privateText = regexp.MustCompile(`(?i)https?://|(?:[a-z]:)?[\\/]{2}|[a-z]:[\\/]|(?:token|cookie|authorization)[=:]|[\w.+-]+@[\w.-]+\.[a-z]{2,}`)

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
	at      time.Time
	event   Event
	privacy uint64
}

type RecorderHealth struct {
	Dropped          uint64 `json:"dropped"`
	Coalesced        uint64 `json:"coalesced"`
	WriteFailures    uint64 `json:"write_failures"`
	LastWriteFailure string `json:"last_write_failure,omitempty"`
}

type Recorder struct {
	version   string
	dev       bool
	privacyMu sync.Mutex
	privacy   atomic.Uint64
	queue     chan entry
	priority  chan entry
	dropped   atomic.Uint64
	coalesced atomic.Uint64
	failures  atomic.Uint64
	lastError atomic.Pointer[time.Time]
}

func New(version string, dev bool) *Recorder {
	if version == "" {
		version = "unknown"
	}
	r := &Recorder{version: reportField(version, 96), dev: dev, queue: make(chan entry, 16), priority: make(chan entry, 8)}
	go r.writeReports()
	return r
}

func (r *Recorder) AllowTrackDetails(allow bool) {
	r.privacyMu.Lock()
	defer r.privacyMu.Unlock()
	if state := r.privacy.Load(); (state&1 != 0) != allow {
		r.privacy.Store(state + 1)
	}
}

func (r *Recorder) Health() RecorderHealth {
	health := RecorderHealth{Dropped: r.dropped.Load(), Coalesced: r.coalesced.Load(), WriteFailures: r.failures.Load()}
	if at := r.lastError.Load(); at != nil {
		health.LastWriteFailure = at.Format(time.RFC3339)
	}
	return health
}

func (r *Recorder) writeFailed() {
	r.failures.Add(1)
	now := time.Now()
	r.lastError.Store(&now)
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

func reportField(value string, limit int) string {
	var buffer strings.Builder
	for _, char := range value {
		if !unicode.IsControl(char) && !unicode.Is(unicode.Cf, char) {
			buffer.WriteRune(char)
			limit--
			if limit == 0 {
				break
			}
		}
	}
	return strings.TrimSpace(buffer.String())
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
	privacy := r.privacy.Load()
	if privacy&1 == 0 {
		event.Song = nil
	} else {
		event.Song = cleanSong(event.Song)
	}
	event.Source = reportField(event.Source, 48)
	event.Code = reportField(event.Code, 80)
	event.Cause = strings.ToLower(strings.Join(strings.Fields(reportField(event.Cause, 100)), " "))
	event.Message = reportField(event.Message, 2048)
	if event.Code == "" {
		event.Code = "operation_failed"
	}
	if event.Playback != nil {
		values := *event.Playback
		values.Codec = reportField(values.Codec, 32)
		values.PositionSeconds, values.DurationSeconds = seconds(values.PositionSeconds), seconds(values.DurationSeconds)
		event.Playback = &values
	}
	queued := entry{at: time.Now(), event: event, privacy: privacy}
	if event.Source == "playback" {
		select {
		case r.priority <- queued:
			return
		default:
		}
	}
	select {
	case r.queue <- queued:
	default:
		r.dropped.Add(1)
	}
}

func (r *Recorder) writeReports() {
	pruneStoredReports()
	sweep := time.NewTicker(reportSweepInterval)
	defer sweep.Stop()
	info := SystemInfo{OS: runtime.GOOS, Arch: runtime.GOARCH, LogicalCPUs: runtime.NumCPU()}
	addPlatformInfo(&info)
	recent := make(map[reportKey]time.Time)
	for {
		var next entry
		select {
		case next = <-r.priority:
		default:
			select {
			case <-sweep.C:
				pruneStoredReports()
				continue
			case next = <-r.priority:
			case next = <-r.queue:
			}
		}
		now := time.Now()
		for key, at := range recent {
			if now.Sub(at) >= 5*time.Second {
				delete(recent, key)
			}
		}
		if len(recent) >= reportLimit {
			r.dropped.Add(1)
			continue
		}
		dir, err := reportFolder()
		if err != nil {
			r.writeFailed()
			continue
		}
		if r.commit(dir, next, info, recent) {
			pruneReports(dir, now)
		}
	}
}

type reportKey struct {
	source, code, cause, song string
}

func (r *Recorder) commit(dir string, next entry, info SystemInfo, recent map[reportKey]time.Time) bool {
	r.privacyMu.Lock()
	defer r.privacyMu.Unlock()
	event := next.event
	state := r.privacy.Load()
	if state&1 == 0 || next.privacy != state {
		event.Song = nil
	}
	key := reportKey{source: event.Source, code: event.Code, cause: event.Cause}
	if event.Song != nil {
		key.song = event.Song.ID
	}
	if !recent[key].IsZero() {
		r.coalesced.Add(1)
		return false
	}
	report := Report{SchemaVersion: 1, OccurredAt: next.at.Format(time.RFC3339Nano),
		AppVersion: r.version, Development: r.dev, PC: info, Error: event}
	if err := writeReport(dir, next.at, report); err != nil {
		r.writeFailed()
		return false
	}
	recent[key] = time.Now()
	return true
}

func writeReport(dir string, at time.Time, report Report) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	if len(data)+1 > reportReadLimit {
		return errors.New("error report is too large")
	}
	file, err := os.CreateTemp(dir, ".error-*")
	if err != nil {
		return err
	}
	temp := file.Name()
	defer os.Remove(temp)
	_, writeErr := file.Write(append(data, '\n'))
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return err
	}
	source := reportSourceName(report.Error.Source)
	for _, clock := range [...]string{"03.04 PM", "03.04.05 PM", "03.04.05.000000000 PM"} {
		name := source + " Error on " + at.Local().Format("02 Jan 2006 at "+clock) + ".json"
		path := filepath.Join(dir, name)
		reservation, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		if err := reservation.Close(); err != nil {
			return errors.Join(err, os.Remove(path))
		}
		if err := os.Rename(temp, path); err != nil {
			return errors.Join(err, os.Remove(path))
		}
		return nil
	}
	return errors.New("error log timestamp is already in use")
}

func reportSourceName(source string) string {
	switch source {
	case "playback":
		return "Playback"
	case "mini_player":
		return "Mini Player"
	case "main_window":
		return "Main Window"
	case "player", "library", "downloads", "search", "catalog", "lyrics", "accounts", "settings":
		return strings.ToUpper(source[:1]) + source[1:]
	default:
		return "App"
	}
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

	cutoff := now.Add(-reportMaxAge)
	remaining := len(reports)
	for _, report := range reports {
		if !report.at.Before(cutoff) && totalBytes <= reportMaxBytes && remaining <= reportLimit {
			break
		}
		if err := os.Remove(filepath.Join(dir, report.Name())); err == nil || errors.Is(err, os.ErrNotExist) {
			totalBytes -= report.Size()
			remaining--
		}
	}
}

type storedReport struct {
	os.FileInfo
	at      time.Time
	decoded *Report
}

func reportTime(name string) (time.Time, bool) {
	layout := reportTimestamp
	match := reportName.FindStringSubmatch(name)
	if match == nil {
		layout = legacyTimestamp
		match = legacyReportName.FindStringSubmatch(name)
	}
	if match == nil {
		return time.Time{}, false
	}
	at, err := time.Parse(layout, match[1])
	return at, err == nil
}

func storedReports(dir string) ([]storedReport, error) {
	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()

	reports := make([]storedReport, 0, len(files))
	for _, file := range files {
		at, timestamped := reportTime(file.Name())
		if !timestamped && !readableReportName.MatchString(file.Name()) {
			continue
		}
		info, err := file.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		entry := storedReport{FileInfo: info, at: at}
		if !timestamped {
			entry.at = info.ModTime()
			if report, ok := readReport(root, file.Name()); ok {
				entry.at, _ = time.Parse(time.RFC3339Nano, report.OccurredAt)
				entry.decoded = &report
			}
		}
		reports = append(reports, entry)
	}
	slices.SortStableFunc(reports, func(a, b storedReport) int { return a.at.Compare(b.at) })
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

	cutoff := time.Now().Add(-reportMaxAge)
	result := make([]Report, 0, min(len(files), reportLimit))
	for i := len(files) - 1; i >= 0 && len(result) < reportLimit; i-- {
		if files[i].at.Before(cutoff) {
			break
		}
		if files[i].decoded != nil {
			result = append(result, *files[i].decoded)
		} else if files[i].Size() <= reportReadLimit {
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

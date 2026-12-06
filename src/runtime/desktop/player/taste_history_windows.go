//go:build windows

package player

import (
	"errors"
	"os"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"wisewave-runtime/desktop/accounts/storage"
	"wisewave-runtime/internal/models"
)

const sqliteReadOnly = 1
const sqliteRow = 100
const sqliteDone = 101
const listeningDay = int64(24 * time.Hour / time.Millisecond)

var listeningSQLite = windows.NewLazySystemDLL("winsqlite3.dll")
var listeningOpen = listeningSQLite.NewProc("sqlite3_open_v2")
var listeningClose = listeningSQLite.NewProc("sqlite3_close")
var listeningPrepare = listeningSQLite.NewProc("sqlite3_prepare_v2")
var listeningBindTimestamp = listeningSQLite.NewProc("sqlite3_bind_int64")
var listeningStep = listeningSQLite.NewProc("sqlite3_step")
var listeningFinalize = listeningSQLite.NewProc("sqlite3_finalize")
var listeningText = listeningSQLite.NewProc("sqlite3_column_text")
var listeningBytes = listeningSQLite.NewProc("sqlite3_column_bytes")
var listeningInteger = listeningSQLite.NewProc("sqlite3_column_int64")
var copyListeningText = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")

func readEarlierListening(since int64) ([]EarlierListening, error) {
	path, err := storage.Path("listening.db")
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("earlier listening history is unavailable")
	}
	if err := listeningSQLite.Load(); err != nil {
		return nil, err
	}
	name, err := windows.BytePtrFromString(path)
	if err != nil {
		return nil, err
	}
	var db uintptr
	code, _, _ := listeningOpen.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), sqliteReadOnly, 0)
	runtime.KeepAlive(name)
	if db != 0 {
		defer listeningClose.Call(db)
	}
	if code != 0 {
		return nil, errors.New("could not open earlier listening history")
	}
	query := []byte("SELECT track_id, title, artist, artist_id, album, album_id, artwork_url, ended_at_ms, listened_ms, track_duration_ms, completed FROM plays WHERE ended_at_ms > ?1 AND listened_ms > 0 ORDER BY id DESC LIMIT 12000\x00")
	var statement uintptr
	code, _, _ = listeningPrepare.Call(db, uintptr(unsafe.Pointer(&query[0])), uintptr(len(query)), uintptr(unsafe.Pointer(&statement)), 0)
	runtime.KeepAlive(query)
	if code != 0 {
		return nil, errors.New("could not read earlier listening records")
	}
	defer listeningFinalize.Call(statement)
	if code, _, _ = listeningBindTimestamp.Call(statement, 1, uintptr(since)); code != 0 {
		return nil, errors.New("could not select earlier listening records")
	}

	readNumber := func(column uintptr) int64 {
		value, _, _ := listeningInteger.Call(statement, column)
		return int64(value)
	}
	readText := func(column uintptr, limit int) string {
		address, _, _ := listeningText.Call(statement, column)
		if address == 0 {
			return ""
		}
		length, _, _ := listeningBytes.Call(statement, column)
		buffer := make([]byte, min(int(length), limit))
		if len(buffer) == 0 {
			return ""
		}
		copyListeningText.Call(uintptr(unsafe.Pointer(&buffer[0])), address, uintptr(len(buffer)))
		return string(buffer)
	}
	end := time.Now().UnixMilli()
	firstDay := end/listeningDay - 30
	var records []EarlierListening
	indices := make(map[string]int)
	for {
		code, _, _ := listeningStep.Call(statement)
		if code == sqliteDone {
			return records, nil
		}
		if code != sqliteRow {
			return nil, errors.New("could not read earlier listening history")
		}
		id := readText(0, 160)
		if id == "" {
			continue
		}
		index, known := indices[id]
		if !known {
			if len(records) >= 400 {
				continue
			}
			index = len(records)
			indices[id] = index
			records = append(records, EarlierListening{Track: models.Track{
				ID: id, Title: readText(1, 180), Artist: readText(2, 180), ArtistID: readText(3, 160),
				Album: readText(4, 180), AlbumID: readText(5, 160), AlbumArtURL: readText(6, 450),
				DurationSeconds: int(max(0, min(86400, readNumber(9)/1000))),
			}})
		}
		entry := &records[index]
		played := min(end, readNumber(7))
		seconds := float64(max(0, min(86_400_000, readNumber(8)))) / 1000
		entry.Seconds += seconds
		entry.LastPlayed = max(entry.LastPlayed, played)
		if readNumber(10) == 1 {
			entry.Completed++
		}
		date := played / listeningDay
		if date < firstDay {
			continue
		}
		found := false
		for index := range entry.Days {
			if entry.Days[index][0] == float64(date) {
				entry.Days[index][1] += seconds
				found = true
				break
			}
		}
		if !found {
			entry.Days = append(entry.Days, [2]float64{float64(date), seconds})
		}
	}
}

package downloader

import (
	"bytes"
	"crypto/sha1"
	"fmt"
	"github.com/tphakala/go-aac/pcm"
	"github.com/tphakala/go-m4a/aacm4a"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"wisewave-runtime/internal/cache"
	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/storage"
)

type downloadResponseBody struct {
	io.Reader
	closed bool
}

func (body *downloadResponseBody) Close() error {
	body.closed = true
	return nil
}

func TestDownloadRetriesRejectedStreamURL(t *testing.T) {
	for _, tc := range []struct {
		name         string
		secondStatus int
	}{
		{"recovered", http.StatusPartialContent},
		{"still expired", http.StatusGone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const id = "saavn:song"
			streams := cache.NewStreamCache()
			streams.Put(id, innertube.ResolvedAudioStream{URL: "old"})
			first := &downloadResponseBody{Reader: strings.NewReader("")}
			second := &downloadResponseBody{Reader: strings.NewReader("audio")}
			var opened []string
			service := &Service{
				streamCache: streams,
				streamResolver: func(trackID, _, _ string) (string, error) {
					if trackID != id || !first.closed {
						t.Fatalf("cache retry used id %q or left the first response open", trackID)
					}
					if _, hit := streams.Get(id); hit {
						t.Fatal("rejected URL survived in the cache")
					}
					streams.Put(id, innertube.ResolvedAudioStream{URL: "new"})
					return "new", nil
				},
				streamOpener: func(streamURL string) (*http.Response, error) {
					opened = append(opened, streamURL)
					if streamURL == "old" {
						return &http.Response{StatusCode: http.StatusForbidden, Body: first}, nil
					}
					return &http.Response{StatusCode: tc.secondStatus, Body: second}, nil
				},
			}
			response, err := service.openDownload(id, "title", "artist", "old")
			if !reflect.DeepEqual(opened, []string{"old", "new"}) {
				t.Fatalf("opened %q", opened)
			}
			if tc.secondStatus == http.StatusPartialContent {
				if err != nil || response.Body != second || second.closed {
					t.Fatalf("successful retry response = %v, error = %v", response, err)
				}
				response.Body.Close()
			} else {
				if _, hit := streams.Get(id); err == nil || !second.closed || hit {
					t.Fatalf("retry returned %v, response closed = %t, cache hit = %t", err, second.closed, hit)
				}
			}
		})
	}
}

func TestStandaloneDownloadsRoundTripProviderIDs(t *testing.T) {
	root := t.TempDir()
	catalog := storage.NewCatalog(root, "http://127.0.0.1")
	service := NewService(catalog, root, nil, nil, nil, nil, nil, cache.NewStreamCache())
	sample := filepath.Join(t.TempDir(), "sample.m4a")
	fixture, err := os.Create(sample)
	if err != nil {
		t.Fatal(err)
	}
	err = aacm4a.EncodeInterleaved(fixture, pcm.Config{SampleRate: 48000, BitDepth: 16, Channels: 1}, make([]byte, 4096*2))
	if closeErr := fixture.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		t.Fatal(err)
	}
	audio, err := os.ReadFile(sample)
	if err != nil {
		t.Fatal(err)
	}
	service.SetStreamResolver(func(string, string, string) (string, error) { return "fixture", nil })
	service.SetStreamOpener(func(string) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusOK,
			Header:     http.Header{"Content-Type": {"audio/mp4"}},
			Body:       io.NopCloser(bytes.NewReader(audio)),
		}, nil
	})

	paths := make(map[string]string)
	for _, id := range []string{"saavn:rjkrTnma", "jiosaavn:Song_-01", "gaana:artist-song", "spotify:trackSong", "gaana:artist+song", "gaana:artist_song"} {
		result, err := service.DownloadTrack(id, "Song", "Artist", "Album", 180)
		if err != nil || result.TrackID != id {
			t.Fatalf("download %q: %v, %v", id, result, err)
		}
		paths[id] = result.AudioFilePath
	}
	legacyPath := filepath.Join(root, "offline", "Artist - Older Song [saavn_Older-01].m4a")
	if err := os.WriteFile(legacyPath, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	paths["saavn:Older-01"] = legacyPath
	legacyRelative, err := filepath.Rel(root, legacyPath)
	if err != nil {
		t.Fatal(err)
	}
	legacyHash := fmt.Sprintf("%x", sha1.Sum([]byte(legacyRelative)))[:12]

	local := filepath.Join(root, "Regular Local Song.m4a")
	if err := os.WriteFile(local, []byte("audio"), 0600); err != nil {
		t.Fatal(err)
	}
	if got := catalog.Rescan(); got != len(paths)+1 {
		t.Fatalf("catalog indexed %d entries, want %d", got, len(paths)+1)
	}
	legacy, ok := catalog.GetTrack(legacyHash)
	if !ok || legacy.ID != "saavn:Older-01" || legacy.FilePath != legacyPath {
		t.Fatalf("legacy catalog ID no longer resolves: %+v", legacy)
	}
	saved, err := service.ListOfflineTracks()
	if err != nil || len(saved) != len(paths) {
		t.Fatalf("offline listing returned %d entries, want %d, err=%v", len(saved), len(paths), err)
	}
	for _, entry := range saved {
		if entry.AudioFilePath != paths[entry.ID] || entry.Artist != "Artist" {
			t.Fatalf("offline listing changed track identity or metadata: %+v", entry)
		}
		indexed, ok := catalog.GetTrack(entry.ID)
		if !ok || indexed.FilePath != entry.AudioFilePath || indexed.ID != entry.ID || indexed.Title != entry.Title {
			t.Fatalf("catalog changed identity for %q: %+v", entry.ID, indexed)
		}
		file, _, err := service.GetOfflineAudioFile(entry.ID)
		if err != nil || file != entry.AudioFilePath {
			t.Fatalf("offline lookup for %q = %q, %v", entry.ID, file, err)
		}
	}
}

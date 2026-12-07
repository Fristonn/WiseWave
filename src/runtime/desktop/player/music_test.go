package player

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wisewave-runtime/internal/cache"
	"wisewave-runtime/internal/external/jiosaavn"
	"wisewave-runtime/internal/innertube"
)

type audioTestTransport func(*http.Request) (*http.Response, error)

func (transport audioTestTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func audioTestResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestAudioRetriesTransportAndRejectedStreams(t *testing.T) {
	const trackID = "saavn:song"
	const stale = "https://aac.saavncdn.com/stale_160.mp4"
	const replacement = "https://aac.saavncdn.com/replacement_160.mp4"
	const replacementDetails = `{"song":{"id":"song","encrypted_media_url":"ID2ieOjCrwfgWvL5sXl4B1ImC5QfbsDypuzQD7IjKImscfhR/udiUBw7tS9a8Gtq"}}`
	for _, tc := range []struct {
		name       string
		staleCode  int
		retryCode  int
		keepOnline bool
	}{
		{"transport error returns nil response", 0, http.StatusPartialContent, true},
		{"rejected replacement is evicted", http.StatusForbidden, http.StatusGone, false},
		{"working replacement is retained", http.StatusUnauthorized, http.StatusPartialContent, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			originalTransport := http.DefaultTransport
			t.Cleanup(func() { http.DefaultTransport = originalTransport })
			http.DefaultTransport = audioTestTransport(func(request *http.Request) (*http.Response, error) {
				if request.URL.Host != "www.jiosaavn.com" || request.URL.Query().Get("pids") != "song" {
					t.Fatalf("unexpected provider request %v", request.URL)
				}
				return audioTestResponse(http.StatusOK, replacementDetails), nil
			})
			streams := cache.NewStreamCache()
			streams.Put(trackID, innertube.ResolvedAudioStream{URL: stale})
			var attempts []string
			audio := Audio{Music: &Music{
				saavn: jiosaavn.NewClient(), streams: streams,
				http: &http.Client{Transport: audioTestTransport(func(request *http.Request) (*http.Response, error) {
					if request.Header.Get("Range") != "bytes=0-4" {
						t.Error("missing requested byte range")
					}
					url := request.URL.String()
					attempts = append(attempts, url)
					switch url {
					case stale:
						if tc.staleCode == 0 {
							return nil, errors.New("transport unavailable")
						}
						return audioTestResponse(tc.staleCode, ""), nil
					case replacement:
						return audioTestResponse(tc.retryCode, "audio"), nil
					default:
						t.Fatalf("unexpected audio request %s", url)
						return nil, nil
					}
				})},
			}}
			request := httptest.NewRequest(http.MethodGet, "/"+trackID, nil)
			request.Header.Set("Range", "bytes=0-4")
			response := httptest.NewRecorder()
			audio.ServeHTTP(response, request)
			if response.Code != tc.retryCode || !strings.EqualFold(response.Body.String(), "audio") {
				t.Fatalf("response = %d %q", response.Code, response.Body.String())
			}
			if len(attempts) != 2 || attempts[0] != stale || attempts[1] != replacement {
				t.Fatalf("opened %v, want stale and replacement", attempts)
			}
			saved, cached := streams.Get(trackID)
			if cached != tc.keepOnline || (cached && saved.URL != replacement) {
				t.Fatalf("cached = %v, stream = %+v", cached, saved)
			}
		})
	}
}

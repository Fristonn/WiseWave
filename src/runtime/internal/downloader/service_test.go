package downloader

import (
	"io"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"wisewave-runtime/internal/cache"
	"wisewave-runtime/internal/innertube"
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

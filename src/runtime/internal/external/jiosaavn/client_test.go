package jiosaavn

import (
	"context"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func encryptMedia(t *testing.T, plaintext string) string {
	t.Helper()
	block, err := des.NewTripleDESCipher(assembleMatrix())
	if err != nil {
		t.Fatal(err)
	}
	ciphertext := make([]byte, len(plaintext))
	for offset := 0; offset < len(plaintext); offset += block.BlockSize() {
		block.Encrypt(ciphertext[offset:], []byte(plaintext[offset:]))
	}
	return base64.StdEncoding.EncodeToString(ciphertext)
}

func withPadding(s string) string {
	padding := byte(des.BlockSize - len(s)%des.BlockSize)
	return s + strings.Repeat(string(padding), int(padding))
}

func TestDecryptMediaPadding(t *testing.T) {
	for _, plaintext := range []string{"123456\x02\x02", "1234567\x01", withPadding("12345678")} {
		got, err := decryptSaavnMediaUrl(encryptMedia(t, plaintext))
		if want := plaintext[:len(plaintext)-int(plaintext[len(plaintext)-1])]; err != nil || got != want {
			t.Fatalf("got %q, %v, want %q", got, err, want)
		}
	}
	for _, plaintext := range []string{"123456\x01\x02", "1234567\x00", "1234567\x09"} {
		if _, err := decryptSaavnMediaUrl(encryptMedia(t, plaintext)); err == nil {
			t.Fatalf("accepted invalid padding in %q", plaintext)
		}
	}
}

type responseTransport func(*http.Request) (*http.Response, error)

func (transport responseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return transport(req)
}

func TestResponseSizeLimit(t *testing.T) {
	body := strings.Repeat(" ", maxResponseSize) + "{}"
	client := &Client{httpClient: &http.Client{Transport: responseTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	_, searchErr := client.SearchContext(t.Context(), "song")
	_, detailsErr := client.ResolveAudioStreamContext(t.Context(), "song", 0)
	for _, err := range []error{searchErr, detailsErr} {
		if err == nil || !strings.Contains(err.Error(), "response exceeds") {
			t.Fatalf("expected size limit error, got %v", err)
		}
	}
	if _, err := readResponse(strings.NewReader(body[:maxResponseSize])); err != nil {
		t.Fatal(err)
	}
}

func TestResolveAudioQualityAndExpiration(t *testing.T) {
	const signedURL = "http://aac.saavncdn.com/song_160.mp4?hdnea=exp%3D2000000000~acl%3D%2F&token=_160.mp4"
	for _, tc := range []struct {
		limit        int
		nested, root any
		bitrate      int
		suffix       string
	}{
		{0, true, nil, 320000, "_320.mp4"},
		{0, "true", nil, 320000, "_320.mp4"},
		{0, false, "true", 160000, "_160.mp4"},
		{0, nil, true, 320000, "_320.mp4"},
		{12000, true, nil, 12000, "_12.mp4"},
		{159999, true, nil, 96000, "_96.mp4"},
		{11999, true, nil, 0, ""},
	} {
		encrypted := encryptMedia(t, withPadding(signedURL))
		client := &Client{httpClient: &http.Client{Transport: responseTransport(func(*http.Request) (*http.Response, error) {
			if tc.bitrate == 0 {
				t.Fatal("unsupported bitrate made a network request")
			}
			body, err := json.Marshal(map[string]any{"song": map[string]any{
				"encrypted_media_url": encrypted, "320kbps": tc.root, "more_info": map[string]any{"320kbps": tc.nested},
			}})
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(body)))}, nil
		})}}
		stream, err := client.ResolveAudioStreamContext(t.Context(), "saavn:song", tc.limit)
		if tc.bitrate == 0 {
			if err == nil {
				t.Fatal("accepted unsupported bitrate")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		wantURL := "https://aac.saavncdn.com/song" + tc.suffix + "?" + strings.SplitN(signedURL, "?", 2)[1]
		if stream.Bitrate != tc.bitrate || stream.URL != wantURL || stream.ExpiresAtMs != 2000000000000 {
			t.Fatalf("unexpected stream %+v", stream)
		}
	}
	now := time.Unix(1900000000, 0)
	unsigned := &url.URL{}
	if ttl := streamExpiration(unsigned, now).Sub(now); ttl != streamFallbackTTL {
		t.Fatalf("fallback TTL %v", ttl)
	}
}

func TestMediaURLAndRedirectPolicy(t *testing.T) {
	initial, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://aac.saavncdn.com/song_160.mp4", nil)
	for _, raw := range []string{
		"http://aac.saavncdn.com/song_160.mp4",
		"https://user@aac.saavncdn.com/song_160.mp4",
		"https://aac.saavncdn.com:8443/song_160.mp4",
		"https://aac.saavncdn.com:/song_160.mp4",
		"https://aac.saavncdn.com/song%5C_160.mp4",
		"https://aac.saavncdn.com/song_160.mp4?token=%xx",
		"https://aac.saavncdn.com/song_160.mp4#fragment",
		"https://aac.saavncdn.com.example.org/song_160.mp4",
	} {
		media, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		redirect := &http.Request{URL: media}
		if validMediaURL(media) || CheckMediaRedirect(redirect, []*http.Request{initial}) == nil {
			t.Errorf("accepted %s", raw)
		}
	}
	redirect, _ := http.NewRequest(http.MethodGet, "https://new.saavncdn.com:443/song_160.mp4", nil)
	if err := CheckMediaRedirect(redirect, []*http.Request{initial}); err != nil {
		t.Fatal(err)
	}
}

func TestCleanText(t *testing.T) {
	if got := cleanText("  Rock &amp; Roll &#x266B; &mdash; &copy;  "); got != "Rock & Roll \u266b \u2014 \u00a9" {
		t.Fatalf("got %q", got)
	}
}

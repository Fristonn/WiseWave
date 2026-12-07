package jiosaavn

import (
	"context"
	"crypto/des"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"wisewave-runtime/internal/innertube"
	"wisewave-runtime/internal/models"
)

const (
	maxResponseSize   = 4 << 20
	streamFallbackTTL = 15 * time.Minute
)

var (
	bitratePattern = regexp.MustCompile(`_(?:12|48|96|160|320)\.mp4$`)
	mediaHostname  = regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+saavncdn\.com$`)
)

type Client struct {
	httpClient *http.Client
}

func NewClient() *Client {
	return &Client{
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

type saavnSearchResponse struct {
	Results []map[string]interface{} `json:"results"`
}

func (c *Client) Search(query string) ([]models.Track, error) {
	return c.SearchContext(context.Background(), query)
}

func (c *Client) SearchContext(ctx context.Context, query string) ([]models.Track, error) {
	apiURL, err := url.Parse("https://www.jiosaavn.com/api.php")
	if err != nil {
		return nil, err
	}

	q := apiURL.Query()
	q.Set("__call", "search.getResults")
	q.Set("_format", "json")
	q.Set("_marker", "0")
	q.Set("q", query)
	q.Set("p", "1")
	q.Set("n", "30")
	apiURL.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", "https://www.jiosaavn.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("saavn search returned %d", resp.StatusCode)
	}

	body, err := readResponse(resp.Body)
	if err != nil {
		return nil, err
	}

	var searchResp saavnSearchResponse
	if err := json.Unmarshal(body, &searchResp); err != nil {
		return nil, err
	}

	var tracks []models.Track
	for _, item := range searchResp.Results {
		if track := parseTrack(item); track != nil {
			tracks = append(tracks, *track)
		}
	}

	return tracks, nil
}

func parseTrack(item map[string]interface{}) *models.Track {
	id, ok := item["id"].(string)
	if !ok || id == "" {
		return nil
	}

	title := extractString(item, "title", "song")
	if title == "" {
		return nil
	}

	moreInfo, _ := item["more_info"].(map[string]interface{})
	artist := extractString(moreInfo, "primary_artists", "singers", "music")
	if artist == "" {
		artist = extractString(item, "primary_artists", "singers")
	}
	if artist == "" {
		artist = "Unknown Artist"
	}

	album := extractString(moreInfo, "album")
	if album == "" {
		album = extractString(item, "album")
	}

	durationSec := extractInt(moreInfo, "duration")
	if durationSec == 0 {
		durationSec = extractInt(item, "duration")
	}

	image := extractString(item, "image")
	image = strings.Replace(image, "150x150", "500x500", 1)
	image = strings.Replace(image, "50x50", "500x500", 1)
	image = strings.Replace(image, "http://", "https://", 1)

	durationText := formatDuration(durationSec)

	return &models.Track{
		ID:              "saavn:" + id,
		Title:           cleanText(title),
		Artist:          cleanText(artist),
		Album:           cleanText(album),
		Duration:        durationText,
		DurationSeconds: durationSec,
		AlbumArtURL:     image,
		StreamURL:       "/api/v1/stream/saavn:" + id,
		IsFavorite:      false,
	}
}

func (c *Client) GetTrackByToken(ctx context.Context, token string) (*models.Track, error) {
	params := url.Values{
		"__call": {"webapi.get"}, "type": {"song"}, "token": {token},
		"_format": {"json"}, "_marker": {"0"}, "cc": {"in"},
		"ctx": {"web6dot0"}, "api_version": {"4"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://www.jiosaavn.com/api.php?"+params.Encode(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", "https://www.jiosaavn.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("saavn song lookup returned %d", resp.StatusCode)
	}
	var result struct {
		Songs []map[string]interface{} `json:"songs"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&result); err != nil {
		return nil, err
	}
	for _, song := range result.Songs {
		link, err := url.Parse(extractString(song, "perma_url"))
		if err != nil || !strings.HasSuffix(strings.TrimRight(link.Path, "/"), "/"+token) {
			continue
		}
		if track := parseTrack(song); track != nil {
			return track, nil
		}
	}
	return nil, fmt.Errorf("saavn track not found for song link")
}

func (c *Client) ResolveAudioStream(saavnID string) (*innertube.ResolvedAudioStream, error) {
	return c.ResolveAudioStreamContext(context.Background(), saavnID, 0)
}

func (c *Client) ResolveAudioStreamContext(ctx context.Context, saavnID string, maxBitrate int) (*innertube.ResolvedAudioStream, error) {
	if maxBitrate > 0 && maxBitrate < 12000 {
		return nil, fmt.Errorf("saavn has no stream within the requested bitrate limit")
	}
	cleanID := strings.TrimPrefix(saavnID, "saavn:")
	cleanID = strings.TrimPrefix(cleanID, "jiosaavn:")

	apiURL, err := url.Parse("https://www.jiosaavn.com/api.php")
	if err != nil {
		return nil, err
	}

	q := apiURL.Query()
	q.Set("__call", "song.getDetails")
	q.Set("_format", "json")
	q.Set("_marker", "0")
	q.Set("cc", "in")
	q.Set("pids", cleanID)
	apiURL.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", "https://www.jiosaavn.com/")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64)")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("saavn details returned %d", resp.StatusCode)
	}

	body, err := readResponse(resp.Body)
	if err != nil {
		return nil, err
	}

	var detailsMap map[string]interface{}
	if err := json.Unmarshal(body, &detailsMap); err != nil {
		return nil, err
	}

	rawTrack, ok := detailsMap[cleanID].(map[string]interface{})
	if !ok || rawTrack == nil {
		return nil, fmt.Errorf("track %s not found on saavn", cleanID)
	}
	if returnedID := extractString(rawTrack, "id"); returnedID != "" && returnedID != cleanID {
		return nil, fmt.Errorf("saavn returned a different track")
	}

	moreInfo, _ := rawTrack["more_info"].(map[string]interface{})
	encryptedURL := extractString(moreInfo, "encrypted_media_url")
	if encryptedURL == "" {
		encryptedURL = extractString(rawTrack, "encrypted_media_url")
	}

	if encryptedURL == "" {
		return nil, fmt.Errorf("no encrypted stream url provided")
	}

	decryptedURL, err := decryptSaavnMediaUrl(encryptedURL)
	if err != nil {
		return nil, err
	}

	bitrate := 160000
	highQuality, known := extractBool(moreInfo["320kbps"])
	if !known {
		highQuality, _ = extractBool(rawTrack["320kbps"])
	}
	switch {
	case maxBitrate > 0 && maxBitrate < 48000:
		bitrate = 12000
	case maxBitrate > 0 && maxBitrate < 96000:
		bitrate = 48000
	case maxBitrate > 0 && maxBitrate < 160000:
		bitrate = 96000
	case highQuality && (maxBitrate <= 0 || maxBitrate >= 320000):
		bitrate = 320000
	}

	parsedURL, err := url.Parse(decryptedURL)
	if err != nil || strings.Contains(decryptedURL, "#") {
		return nil, fmt.Errorf("invalid saavn audio URL")
	}
	if parsedURL.Scheme == "http" {
		parsedURL.Scheme = "https"
	}
	if !validMediaURL(parsedURL) {
		return nil, fmt.Errorf("invalid saavn audio host")
	}
	targetBitrateTag := fmt.Sprintf("_%d.mp4", bitrate/1000)
	if !bitratePattern.MatchString(parsedURL.EscapedPath()) {
		return nil, fmt.Errorf("unrecognized saavn audio bitrate")
	}
	if path := parsedURL.EscapedPath(); !strings.HasSuffix(path, targetBitrateTag) {
		parsedURL.RawPath = bitratePattern.ReplaceAllString(path, targetBitrateTag)
		parsedURL.Path, _ = url.PathUnescape(parsedURL.RawPath)
	}
	now := time.Now()
	expires := streamExpiration(parsedURL, now)
	if !expires.After(now) {
		return nil, fmt.Errorf("saavn audio URL has expired")
	}
	duration := extractInt(moreInfo, "duration")
	if duration == 0 {
		duration = extractInt(rawTrack, "duration")
	}

	return &innertube.ResolvedAudioStream{
		URL:         parsedURL.String(),
		Bitrate:     bitrate,
		MimeType:    "audio/mp4",
		Codec:       "AAC",
		DurationMs:  int64(max(0, duration)) * 1000,
		Itag:        140,
		ExpiresAtMs: expires.UnixMilli(),
	}, nil
}

func readResponse(reader io.Reader) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(reader, maxResponseSize+1))
	if err != nil {
		return nil, err
	}
	if len(body) > maxResponseSize {
		return nil, fmt.Errorf("saavn response exceeds %d bytes", maxResponseSize)
	}
	return body, nil
}

func validMediaURL(media *url.URL) bool {
	host := strings.ToLower(media.Hostname())
	authority := strings.ToLower(media.Host)
	_, queryErr := url.QueryUnescape(media.RawQuery)
	return media.Scheme == "https" && media.Opaque == "" && media.User == nil &&
		(authority == host || authority == host+":443") && mediaHostname.MatchString(host) &&
		media.Path != "" && strings.IndexFunc(media.Path, func(r rune) bool { return r < 32 || r == 127 || r == '\\' }) < 0 &&
		media.Fragment == "" && queryErr == nil
}

func CheckMediaRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= 10 {
		return fmt.Errorf("stopped after 10 redirects")
	}
	if len(via) != 0 && mediaHostname.MatchString(strings.ToLower(via[0].URL.Hostname())) && !validMediaURL(req.URL) {
		return fmt.Errorf("invalid saavn audio redirect")
	}
	return nil
}

func streamExpiration(media *url.URL, now time.Time) time.Time {
	var expires time.Time
	record := func(value string) {
		seconds, err := strconv.ParseInt(value, 10, 64)
		if err == nil && seconds > 0 && seconds <= 253402300799 {
			candidate := time.Unix(seconds, 0)
			if expires.IsZero() || candidate.Before(expires) {
				expires = candidate
			}
		}
	}
	for key, values := range media.Query() {
		for _, value := range values {
			switch strings.ToLower(key) {
			case "exp", "expires":
				record(value)
			case "hdnea", "hdnts":
				for part := range strings.SplitSeq(value, "~") {
					if expiry, ok := strings.CutPrefix(part, "exp="); ok {
						record(expiry)
					}
				}
			}
		}
	}
	if expires.IsZero() {
		return now.Add(streamFallbackTTL)
	}
	return expires
}

func decryptSaavnMediaUrl(encrypted string) (string, error) {
	ciphertext, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encrypted))
	if err != nil {
		return "", err
	}

	vector := assembleMatrix()
	block, err := des.NewTripleDESCipher(vector)
	if err != nil {
		return "", err
	}

	blockSize := block.BlockSize()
	if len(ciphertext)%blockSize != 0 || len(ciphertext) == 0 {
		return "", fmt.Errorf("invalid ciphertext block alignment")
	}

	plaintext := make([]byte, len(ciphertext))
	for i := 0; i < len(ciphertext); i += blockSize {
		block.Decrypt(plaintext[i:i+blockSize], ciphertext[i:i+blockSize])
	}

	padding := int(plaintext[len(plaintext)-1])
	if padding == 0 || padding > blockSize {
		return "", fmt.Errorf("invalid saavn media padding")
	}
	for _, value := range plaintext[len(plaintext)-padding:] {
		if int(value) != padding {
			return "", fmt.Errorf("invalid saavn media padding")
		}
	}

	return string(plaintext[:len(plaintext)-padding]), nil
}

func assembleMatrix() []byte {
	seedMatrix := [...]byte{151, 112, 143, 240, 180, 125, 165, 253}
	assembled := make([]byte, 24)
	for i := 0; i < 8; i++ {
		stepA := byte(((i*37 + 0x4B) * 13) & 0xFF)
		stepC := byte(((i*59 + 0x8D) * 7) & 0xFF)
		val := byte(((int(stepA) ^ int(seedMatrix[i])) + int(stepC)) & 0xFF)
		assembled[i] = val
		assembled[i+8] = val
		assembled[i+16] = val
	}
	return assembled
}

func extractString(m map[string]interface{}, keys ...string) string {
	if m == nil {
		return ""
	}
	for _, key := range keys {
		if val, exists := m[key]; exists && val != nil {
			if s, ok := val.(string); ok && strings.TrimSpace(s) != "" {
				return s
			}
		}
	}
	return ""
}

func extractInt(m map[string]interface{}, keys ...string) int {
	if m == nil {
		return 0
	}
	for _, key := range keys {
		if val, exists := m[key]; exists && val != nil {
			switch v := val.(type) {
			case float64:
				return int(v)
			case int:
				return v
			case string:
				if parsed, err := strconv.Atoi(v); err == nil {
					return parsed
				}
			}
		}
	}
	return 0
}

func extractBool(value any) (bool, bool) {
	switch value := value.(type) {
	case bool:
		return value, true
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true":
			return true, true
		case "false":
			return false, true
		}
	}
	return false, false
}

func formatDuration(sec int) string {
	if sec <= 0 {
		return "0:00"
	}
	minutes := sec / 60
	seconds := sec % 60
	return fmt.Sprintf("%d:%02d", minutes, seconds)
}

func cleanText(s string) string {
	return strings.TrimSpace(html.UnescapeString(s))
}

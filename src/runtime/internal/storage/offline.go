package storage

import (
	"encoding/base64"
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"

	"wisewave-runtime/internal/models"
)

var offlineFilenameID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)
var legacyProviderSuffix = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

const encodedProviderIDPrefix = "id~"

func isOfflineProviderTrackID(id string) bool {
	provider, value, ok := strings.Cut(id, ":")
	switch provider {
	case "saavn", "jiosaavn", "gaana", "spotify":
		return ok && value != "" && !strings.ContainsAny(value, "/\\?#") &&
			strings.IndexFunc(value, func(r rune) bool { return r < 32 || r == 127 }) < 0
	default:
		return false
	}
}

func ProviderDownloadFileID(id string) string {
	if isOfflineProviderTrackID(id) {
		provider, value, _ := strings.Cut(id, ":")
		if legacyProviderSuffix.MatchString(value) {
			return provider + "_" + value
		}
		return encodedProviderIDPrefix + base64.RawURLEncoding.EncodeToString([]byte(id))
	}
	return ""
}

func OfflineFileIdentity(stem string) (id, title string) {
	start := strings.LastIndexByte(stem, '[')
	if start < 0 || !strings.HasSuffix(stem, "]") {
		return stem, stem
	}
	raw := stem[start+1 : len(stem)-1]
	title = strings.TrimSpace(stem[:start])
	if encoded, ok := strings.CutPrefix(raw, encodedProviderIDPrefix); ok {
		if decoded, err := base64.RawURLEncoding.Strict().DecodeString(encoded); err == nil && isOfflineProviderTrackID(string(decoded)) {
			return string(decoded), title
		}
	}
	if provider, suffix, ok := strings.Cut(raw, "_"); ok && legacyProviderSuffix.MatchString(suffix) {
		legacyID := provider + ":" + suffix
		if isOfflineProviderTrackID(legacyID) {
			return legacyID, title
		}
	}
	if offlineFilenameID.MatchString(raw) {
		return raw, title
	}
	return stem, stem
}

func ReadOfflineTrackMetadata(audioPath string) (models.Track, bool) {
	file, err := os.Open(audioPath + ".json")
	if err != nil {
		return models.Track{}, false
	}
	defer file.Close()
	const sizeLimit = 64 << 10
	data, err := io.ReadAll(io.LimitReader(file, sizeLimit+1))
	if err != nil || len(data) > sizeLimit {
		return models.Track{}, false
	}
	var track models.Track
	if json.Unmarshal(data, &track) != nil || track.ID == "" {
		return models.Track{}, false
	}
	return track, true
}

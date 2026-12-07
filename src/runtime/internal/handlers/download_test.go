package handlers

import (
	"archive/zip"
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/gofiber/fiber/v2"
	"wisewave-runtime/internal/downloader"
	"wisewave-runtime/internal/storage"
)

func TestOfflineProviderIDThroughHTTPRoutes(t *testing.T) {
	const id = "saavn:literal%value"
	const encoded = "saavn:literal%25value"
	const audio = "offline audio"
	root := t.TempDir()
	downloads := downloader.NewService(nil, root, nil, nil, nil, nil, nil, nil)
	file := filepath.Join(root, "offline", "Artist - Song ["+storage.ProviderDownloadFileID(id)+"].m4a")
	if err := os.WriteFile(file, []byte(audio), 0600); err != nil {
		t.Fatal(err)
	}
	catalog := storage.NewCatalog(root, "http://127.0.0.1")
	indexed, ok := catalog.GetTrack(id)
	if !ok || indexed.StreamURL != "http://127.0.0.1/api/v1/stream/"+encoded {
		t.Fatalf("indexed track: %+v", indexed)
	}

	app := fiber.New()
	stream := NewStreamHandler(catalog, root, nil, nil, nil, nil, nil)
	app.Get("/api/v1/stream/:id", stream.HandleStream)
	app.Get("/api/v1/download/:id/bundle", NewDownloadHandler(downloads).HandleDownloadBundle)
	response, err := app.Test(httptest.NewRequest(http.MethodGet, "/api/v1/stream/"+encoded, nil))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(response.Body)
	response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || string(data) != audio {
		t.Fatalf("offline stream returned %d %q, %v", response.StatusCode, data, err)
	}
	response, err = app.Test(httptest.NewRequest(http.MethodGet, "/api/v1/download/"+encoded+"/bundle", nil))
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err = io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("offline bundle returned %d %q, %v", response.StatusCode, data, err)
	}
	bundle, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(bundle.File) != 1 || bundle.File[0].Name != filepath.Base(file) {
		t.Fatalf("unexpected offline bundle contents: %+v, %v", bundle, err)
	}
}

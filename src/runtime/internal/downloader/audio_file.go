package downloader

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/fgn/puropus"
	"github.com/tphakala/go-m4a"
)

const maxOfflineAudioBytes = 128 << 20

var fullAudioRange = regexp.MustCompile(`(?i)^bytes 0-([0-9]+)/([0-9]+)$`)

func completeAudioLength(resp *http.Response) (int64, error) {
	value := resp.Header.Get("Content-Range")
	if resp.StatusCode != http.StatusPartialContent && value == "" {
		return resp.ContentLength, nil
	}
	fields := fullAudioRange.FindStringSubmatch(value)
	if len(fields) == 3 {
		end, endErr := strconv.ParseInt(fields[1], 10, 64)
		size, sizeErr := strconv.ParseInt(fields[2], 10, 64)
		if endErr == nil && sizeErr == nil && size > 0 && end == size-1 && (resp.ContentLength <= 0 || resp.ContentLength == size) {
			return size, nil
		}
	}
	return 0, fmt.Errorf("audio source returned an incomplete range")
}

func detectAudioExtension(leading []byte) string {
	switch {
	case bytes.HasPrefix(leading, []byte("OggS")):
		return ".ogg"
	case bytes.HasPrefix(leading, []byte{0x1a, 0x45, 0xdf, 0xa3}):
		return ".webm"
	case len(leading) >= 8 && string(leading[4:8]) == "ftyp":
		return ".m4a"
	}
	return ""
}

func validateOfflineAudio(file *os.File, ext string) error {
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch ext {
	case ".ogg", ".webm":
		source, err := puropus.ReadPackets(file)
		if err == nil && source.Duration() > 0 {
			return nil
		}
	case ".m4a":
		container, err := m4a.NewReader(file)
		if err == nil {
			info := container.Info()
			if info.Codec == m4a.CodecAACLC && len(info.ASC) > 0 && info.Duration > 0 {
				for frames := 0; ; frames++ {
					data, readErr := container.ReadFrame()
					if readErr == io.EOF && frames > 0 {
						return nil
					}
					if readErr != nil || len(data) == 0 {
						break
					}
				}
			}
		}
	}
	return fmt.Errorf("unsupported or incomplete audio for offline playback")
}

func writeDownloadBytes(path string, data []byte) error {
	return writeDownloadFile(path, func(file *os.File) error { _, err := file.Write(data); return err })
}

func writeDownloadFile(path string, write func(*os.File) error) error {
	file, err := os.CreateTemp(filepath.Dir(path), ".tmp_*")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	err = write(file)
	if err == nil {
		err = file.Sync()
	}
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(file.Name(), path)
}

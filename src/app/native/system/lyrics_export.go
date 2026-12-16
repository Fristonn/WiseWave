package system

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/egoist/mygo"
)

type LyricsExport struct{}

func (LyricsExport) Save(ctx context.Context, name string, content string) (bool, error) {
	return saveLyrics(ctx, name, content, mygo.Dialog.Save)
}

func saveLyrics(ctx context.Context, name string, content string, choose func(mygo.SaveDialogOptions) (string, error)) (bool, error) {
	ext := strings.ToLower(filepath.Ext(name))
	label := "Plain lyrics"
	if ext == ".lrc" {
		label = "Synced lyrics"
	} else if ext != ".txt" {
		return false, errors.New("invalid lyric file type")
	}
	if name != filepath.Base(name) || len(name) > 416 || strings.ContainsAny(name, "<>:\"/\\|?*") ||
		strings.ContainsFunc(name, unicode.IsControl) || !utf8.ValidString(name) {
		return false, errors.New("invalid lyric filename")
	}
	if len(content) > 1<<20 || strings.TrimSpace(content) == "" || !utf8.ValidString(content) || strings.ContainsRune(content, 0) {
		return false, errors.New("invalid lyric content")
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	defaultPath := name
	if downloads, err := mygo.App.Path(mygo.PathDownloads); err == nil && downloads != "" {
		defaultPath = filepath.Join(downloads, name)
	}
	path, err := choose(mygo.SaveDialogOptions{
		Parent: mygo.CallerWindow(ctx), Title: "Save lyrics", DefaultPath: defaultPath,
		Filters:           []mygo.FileFilter{{Name: label, Extensions: []string{ext[1:]}}},
		CreateDirectories: true,
	})
	if err != nil || path == "" {
		return false, err
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	if !filepath.IsAbs(path) {
		return false, errors.New("invalid lyric destination")
	}

	file, err := os.CreateTemp(filepath.Dir(path), ".wisewave-lyrics-*")
	if err != nil {
		return false, err
	}
	temp := file.Name()
	defer os.Remove(temp)
	_, writeErr := io.WriteString(file, content)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		return false, err
	}
	if err := os.Rename(temp, path); err != nil {
		return false, err
	}
	return true, nil
}

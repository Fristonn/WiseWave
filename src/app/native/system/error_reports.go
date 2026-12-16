package system

import (
	"errors"

	"github.com/egoist/mygo"
	"wisewave-runtime/desktop/reports"
)

type ErrorReports struct {
	recorder *reports.Recorder
}

func NewErrorReports(recorder *reports.Recorder) *ErrorReports {
	return &ErrorReports{recorder: recorder}
}

func (e *ErrorReports) SetPrivateListening(private bool) {
	e.recorder.AllowTrackDetails(!private)
}

func (e *ErrorReports) Record(source, code string) {
	switch source {
	case "player", "library", "downloads", "search", "catalog", "lyrics", "accounts", "mini_player", "settings", "main_window":
	default:
		return
	}
	switch code {
	case "operation_failed", "script_error", "unhandled_rejection":
	default:
		return
	}
	e.recorder.Add(reports.Event{Source: source, Code: code})
}

func (e *ErrorReports) OpenFolder() error {
	dir, err := reports.Folder()
	if err != nil {
		return errors.New("Couldn't open the error logs folder")
	}
	if err := mygo.Shell.OpenPath(dir); err != nil {
		return errors.New("Couldn't open the error logs folder")
	}
	return nil
}

func (e *ErrorReports) Health() reports.RecorderHealth { return e.recorder.Health() }

func (e *ErrorReports) List() ([]reports.Report, error) {
	return reports.List()
}

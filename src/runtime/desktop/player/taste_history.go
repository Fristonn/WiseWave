package player

import "wisewave-runtime/internal/models"

type EarlierListening struct {
	Track      models.Track `json:"track"`
	Seconds    float64      `json:"seconds"`
	Completed  int          `json:"completed"`
	LastPlayed int64        `json:"lastPlayed"`
	Days       [][2]float64 `json:"days"`
}

func (m *Music) ReadEarlierListening(since int64) ([]EarlierListening, error) {
	return readEarlierListening(max(0, since))
}

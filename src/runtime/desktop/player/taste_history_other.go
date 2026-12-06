//go:build !windows

package player

func readEarlierListening(_ int64) ([]EarlierListening, error) {
	return nil, nil
}

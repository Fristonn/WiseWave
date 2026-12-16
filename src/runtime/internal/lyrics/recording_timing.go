package lyrics

import (
	"slices"
	"strings"
)

// AlignRecordingTiming adjusts verified cues without modifying the provider cache.
func AlignRecordingTiming(recordingID string, record *Record) *Record {
	if record == nil || recordingID != "5HZ7QBnMX34" || record.Source != "youlyplus" ||
		record.Type != "syllable" || record.Duration != 213 {
		return record
	}
	const originalStart int64 = 41000
	const adjustedStart int64 = 40200
	const shift = adjustedStart - originalStart
	expectedStarts := [...]int64{41000, 41320, 41630, 41880, 42070, 42250}
	for i := 1; i+1 < len(record.Lines); i++ {
		before, cue, after := record.Lines[i-1], record.Lines[i], record.Lines[i+1]
		if before.StartTimeMs != 38830 || before.EndTimeMs != 40820 || before.IsBackground ||
			cue.StartTimeMs != originalStart || cue.EndTimeMs != 42570 || cue.IsBackground ||
			after.StartTimeMs != 42760 || len(cue.Syllables) != len(expectedStarts) {
			continue
		}
		for j, unit := range cue.Syllables {
			if unit.IsBackground || unit.StartTimeMs != expectedStarts[j] ||
				unit.EndTimeMs <= unit.StartTimeMs || unit.EndTimeMs > cue.EndTimeMs {
				return record
			}
		}
		for _, unit := range before.Syllables {
			if unit.StartTimeMs >= adjustedStart {
				return record
			}
		}

		fixed := *record
		fixed.Lines = slices.Clone(record.Lines)
		before.Syllables = slices.Clone(before.Syllables)
		before.EndTimeMs = adjustedStart
		for j := range before.Syllables {
			before.Syllables[j].EndTimeMs = min(before.Syllables[j].EndTimeMs, adjustedStart)
		}
		cue.Syllables = slices.Clone(cue.Syllables)
		cue.StartTimeMs += shift
		cue.EndTimeMs += shift
		for j := range cue.Syllables {
			cue.Syllables[j].StartTimeMs += shift
			cue.Syllables[j].EndTimeMs += shift
		}
		fixed.Lines[i-1], fixed.Lines[i] = before, cue
		oldPrefix := FormatTimestamp(originalStart)
		newPrefix := FormatTimestamp(adjustedStart)
		rows := strings.Split(record.SyncedLyrics, "\n")
		for j, row := range rows {
			if strings.HasPrefix(row, oldPrefix) && strings.TrimSpace(strings.TrimPrefix(row, oldPrefix)) == cue.Text {
				rows[j] = newPrefix + strings.TrimPrefix(row, oldPrefix)
				fixed.SyncedLyrics = strings.Join(rows, "\n")
				break
			}
		}
		return &fixed
	}
	return record
}

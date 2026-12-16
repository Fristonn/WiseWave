package lyrics

import (
	"strings"
	"testing"
)

func TestAlignRecordingTiming(t *testing.T) {
	record := &Record{
		Source: "youlyplus", Type: "syllable", Duration: 213, PlainLyrics: "before\ncue\nafter",
		Lines: []Line{
			{Text: "before", StartTimeMs: 38830, EndTimeMs: 40820, Syllables: []Syllable{{StartTimeMs: 39770, EndTimeMs: 40820}}},
			{Text: "cue", StartTimeMs: 41000, EndTimeMs: 42570},
			{Text: "after", StartTimeMs: 42760},
		},
	}
	starts := []int64{41000, 41320, 41630, 41880, 42070, 42250, 42570}
	for i := range len(starts) - 1 {
		record.Lines[1].Syllables = append(record.Lines[1].Syllables, Syllable{StartTimeMs: starts[i], EndTimeMs: starts[i+1]})
	}
	record.SyncedLyrics = BuildSyncedLrc(record.Lines)

	const id = "5HZ7QBnMX34"
	fixed := AlignRecordingTiming(id, record)
	if fixed == record || fixed.Lines[1].StartTimeMs != 40200 || fixed.Lines[1].Syllables[2].StartTimeMs != 40830 {
		t.Fatalf("cue did not move with its syllables: %+v", fixed.Lines[1])
	}
	if fixed.Lines[0].EndTimeMs != fixed.Lines[1].StartTimeMs || fixed.Lines[0].Syllables[0].EndTimeMs != 40200 ||
		fixed.Lines[2].StartTimeMs != 42760 {
		t.Fatal("correction overlaps the previous cue or shifts the next cue")
	}
	if !strings.Contains(fixed.SyncedLyrics, "[00:40.20] cue") || fixed.PlainLyrics != record.PlainLyrics {
		t.Fatal("export did not preserve text and apply corrected timing")
	}
	if record.Lines[0].Syllables[0].EndTimeMs != 40820 || record.Lines[1].Syllables[0].StartTimeMs != 41000 ||
		!strings.Contains(record.SyncedLyrics, "[00:41.00] cue") {
		t.Fatal("provider record was mutated")
	}
	if AlignRecordingTiming("abcdefghijk", record) != record || AlignRecordingTiming(id, fixed) != fixed {
		t.Fatal("correction changed another recording or was applied twice")
	}
	other := *record
	other.Source = "lrclib"
	if AlignRecordingTiming(id, &other) != &other {
		t.Fatal("correction changed another provider")
	}
	record.Lines[1].Syllables[0].StartTimeMs++
	if AlignRecordingTiming(id, record) != record {
		t.Fatal("correction changed revised provider timing")
	}
}

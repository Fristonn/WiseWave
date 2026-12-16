package lyrics

import "strings"

func hasCollapsedLyricTiming(lines []Line) bool {
	const minLines = 8
	const minSpanMs = 1000
	var count int
	var first, last int64
	for _, line := range lines {
		if line.IsBackground || strings.TrimSpace(line.Text) == "" {
			continue
		}
		if count == 0 || line.StartTimeMs < first {
			first = line.StartTimeMs
		}
		if count == 0 || line.StartTimeMs > last {
			last = line.StartTimeMs
		}
		count++
		if last-first >= minSpanMs {
			return false
		}
	}
	return count >= minLines
}

func withoutCollapsedLyricTiming(doc *LyricsDocument) *LyricsDocument {
	if !hasCollapsedLyricTiming(doc.Lines) {
		return doc
	}
	plain := doc.PlainLyrics
	if strings.TrimSpace(plain) == "" {
		plain = BuildPlainLyrics(doc.Lines)
	}
	result := *doc
	result.Type = "plain"
	result.PlainLyrics = plain
	result.SyncedLyrics = ""
	result.Lines = nil
	result.rejectedTiming = true
	return &result
}

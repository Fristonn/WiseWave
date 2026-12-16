package player

import (
	"bytes"
	"errors"
	"io"
	"sync"
	"testing"
	"testing/synctest"
)

func TestOpusStreamBufferLimit(t *testing.T) {
	const limit = 100000
	for _, tc := range []struct {
		name string
		size int
		err  error
	}{
		{"under limit", limit - 1, io.EOF},
		{"exact limit", limit, io.EOF},
		{"over limit", limit + 1, errOpusPlaybackLimit},
		{"well over limit", 2 * limit, errOpusPlaybackLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				data := bytes.Repeat([]byte{0x7a}, tc.size)
				input := bytes.NewReader(data)
				cached := make(chan []byte, 1)
				sb := &streamBuffer{
					closeSource: func() error { return nil },
					onComplete:  func(data []byte) { cached <- data },
				}
				sb.cond = sync.NewCond(&sb.mu)
				go sb.fetch(io.NopCloser(input), limit)
				reader := &streamBufferReader{sb: sb}
				got, err := io.ReadAll(reader)
				if tc.err == io.EOF {
					if err != nil {
						t.Fatal(err)
					}
				} else if !errors.Is(err, tc.err) {
					t.Fatalf("read error %v, want %v", err, tc.err)
				}
				if !bytes.Equal(got, data[:min(tc.size, limit)]) {
					t.Fatalf("read %d incorrect bytes", len(got))
				}
				synctest.Wait()
				if sb.err != tc.err || !sb.done || cap(sb.data) > limit {
					t.Fatalf("buffer done=%v err=%v cap=%d", sb.done, sb.err, cap(sb.data))
				}
				if input.Len() != max(0, tc.size-limit-1) {
					t.Fatalf("%d unread bytes; source was not stopped at limit + 1", input.Len())
				}
				select {
				case saved := <-cached:
					if tc.err != io.EOF || !bytes.Equal(got, saved) {
						t.Fatal("incomplete or incorrect audio was sent to the cache")
					}
				default:
					if tc.err == io.EOF {
						t.Fatal("complete audio was not sent to the cache")
					}
				}
			})
		})
	}
}

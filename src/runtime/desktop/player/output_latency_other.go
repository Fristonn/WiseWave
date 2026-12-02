//go:build !windows || (!amd64 && !arm64)

package player

type audioOutputLatency struct{}

func (*audioOutputLatency) milliseconds() int {
	return 0
}

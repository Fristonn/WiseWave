package search

import (
	"context"
	"time"
	"wisewave-runtime/internal/models"
)

type entry struct {
	tracks  []models.Track
	expires time.Time
}
type flight struct {
	done    chan struct{}
	cancel  context.CancelFunc
	waiters int
	tracks  []models.Track
	err     error
}

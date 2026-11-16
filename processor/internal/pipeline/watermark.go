package pipeline

import "time"

// Watermark advances on ingest time even when all partitions are idle.
// An out-of-order arrival never moves an existing trace's deadline backwards.
type Watermark struct {
	Idle time.Duration
	last time.Time
}

func (w *Watermark) Advance(now time.Time) time.Time {
	next := now.Add(-w.Idle)
	if next.After(w.last) {
		w.last = next
	}
	return w.last
}

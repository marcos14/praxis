package llm

import (
	"context"
	"time"
)

// RecordWaits replaces the wait between attempts: it records each wait and does not wait, unless the
// context already ended. The returned function restores it.
func RecordWaits(waits *[]time.Duration) func() {
	old := sleep
	sleep = func(ctx context.Context, d time.Duration) error {
		*waits = append(*waits, d)
		return ctx.Err()
	}
	return func() { sleep = old }
}

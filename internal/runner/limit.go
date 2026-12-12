package runner

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/marcos14/praxis/internal/core"
)

// LimitError is a time limit that ran out, in words a person understands. It still is a
// context.DeadlineExceeded for errors.Is.
type LimitError struct{ text string }

func (e *LimitError) Error() string { return e.text }
func (e *LimitError) Unwrap() error { return context.DeadlineExceeded }

// StageLimit is the error of a stage (agent, copies and gates) that outlived the limit of
// the product.
func StageLimit(minutes int) error {
	return &LimitError{fmt.Sprintf("limite de tempo da etapa esgotado (%d min)", minutes)}
}

// limitError names the limit that ended a command: the stage's, carried by the context of
// the engine, or the gate's own (limit > 0 with the parent still running). A cancelled run
// and any other error pass unchanged.
func limitError(parent, ctx context.Context, limit time.Duration, err error) error {
	switch {
	case errors.Is(parent.Err(), context.DeadlineExceeded):
		return &LimitError{"limite de tempo da etapa esgotado"}
	case limit > 0 && parent.Err() == nil && errors.Is(ctx.Err(), context.DeadlineExceeded):
		return GateLimit(limit)
	}
	return err
}

// GateLimit is the error of a gate that outlived its own limit, with the stage still running.
func GateLimit(limit time.Duration) error {
	text := fmt.Sprintf("%d s", int(limit.Seconds()))
	if limit >= time.Minute && limit%time.Minute == 0 {
		text = fmt.Sprintf("%d min", int(limit.Minutes()))
	}
	return &LimitError{core.GateLimitWords + " (" + text + ")"}
}

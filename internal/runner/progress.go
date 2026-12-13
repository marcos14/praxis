package runner

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/marcos14/praxis/internal/gitops"
	"github.com/marcos14/praxis/internal/security"
)

// RecoveryContext is cleanup only. It does not change the stage's budget or
// verdict, and has one host deadline shared by all cleanup using the context.
const recoveryLimit = 45 * time.Second

type recoveryKey struct{}
type recoveryWindowKey struct{}
type recoveryWindow struct {
	mu     sync.Mutex
	ctx    context.Context
	cancel context.CancelFunc
}

// WithRecoveryWindow shares one lazy recovery deadline across VM collection and
// checkpoint validation of the same run. Closing one operation cannot extend it.
func WithRecoveryWindow(ctx context.Context) (context.Context, func()) {
	w := &recoveryWindow{}
	return context.WithValue(ctx, recoveryWindowKey{}, w), func() {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.cancel != nil {
			w.cancel()
		}
	}
}

func RecoveryContext(ctx context.Context) (context.Context, context.CancelFunc) {
	if ctx.Value(recoveryKey{}) != nil {
		return ctx, func() {}
	}
	if w, ok := ctx.Value(recoveryWindowKey{}).(*recoveryWindow); ok {
		w.mu.Lock()
		defer w.mu.Unlock()
		if w.ctx == nil {
			c, cancel := context.WithTimeout(context.WithoutCancel(ctx), recoveryLimit)
			w.ctx = context.WithValue(c, recoveryKey{}, true)
			w.cancel = cancel
		}
		return w.ctx, func() {}
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), recoveryLimit)
	return context.WithValue(c, recoveryKey{}, true), cancel
}

// PrepareProgress keeps only bounded, masked notes. In particular no agent patch
// or manifest from an earlier run is accepted as a controller checkpoint.
func PrepareProgress(dir string, secrets []string) error {
	notes, err := gitops.ReadCheckpointFile(dir, progressFile, 1<<20)
	if err != nil || !utf8.Valid(notes) {
		notes = nil
	}
	if err = os.RemoveAll(dir); err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if len(notes) > 0 {
		text := security.Redact(string(notes), secrets...)
		for _, secret := range secrets {
			if secret != "" {
				text = strings.ReplaceAll(text, secret, "[REDACTED]")
			}
		}
		return os.WriteFile(filepath.Join(dir, progressFile), []byte(text), 0600)
	}
	return nil
}

// Only these bounded, untrusted working files cross the kept VM share. A VM
// cannot publish a controller manifest or cause an unbounded recursive copy.
func copyProgress(ctx context.Context, src, dst string) error {
	if err := os.MkdirAll(dst, 0700); err != nil {
		return err
	}
	if info, err := os.Lstat(dst); err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("pasta de andamento inválida")
	}
	for _, entry := range []struct {
		name  string
		limit int64
	}{{progressFile, 1 << 20}, {"parcial.patch", gitops.CheckpointBytes}} {
		if err := ctx.Err(); err != nil {
			return err
		}
		data, err := gitops.ReadCheckpointFile(src, entry.name, entry.limit)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		file, err := os.CreateTemp(dst, ".note-")
		if err != nil {
			return err
		}
		name := file.Name()
		_, err = file.Write(data)
		closeErr := file.Close()
		if err == nil {
			err = closeErr
		}
		if err == nil {
			err = os.Rename(name, filepath.Join(dst, entry.name))
		}
		os.Remove(name)
		if err != nil {
			return err
		}
	}
	return nil
}

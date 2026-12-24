package platform

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// FileLock is a cross-process lock, released on Release or process exit.
type FileLock struct{ f *os.File }

func (l *FileLock) Release() {
	if l != nil && l.f != nil {
		l.f.Close()
		l.f = nil
	}
}

// Lock blocks until the named lock is acquired or ctx ends.
func Lock(ctx context.Context, name string) (*FileLock, error) {
	return AcquireSlot(ctx, name, 1, nil)
}

// AcquireSlot takes one of n slots for key, polling until one frees up or ctx
// ends. onWait is called once if the caller has to wait.
func AcquireSlot(ctx context.Context, key string, n int, onWait func()) (*FileLock, error) {
	if n < 1 {
		n = 1
	}
	if err := os.MkdirAll(LocksRoot(), 0o700); err != nil {
		return nil, err
	}
	waited := false
	for {
		for i := 0; i < n; i++ {
			f, ok, err := tryLockFile(filepath.Join(LocksRoot(), fmt.Sprintf("%s.%d.lock", key, i)))
			if err != nil {
				return nil, err
			}
			if ok {
				return &FileLock{f: f}, nil
			}
		}
		if !waited && onWait != nil {
			onWait()
		}
		waited = true
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
	}
}

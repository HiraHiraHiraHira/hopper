//go:build !windows

package gpu

import (
	"context"
	"sync"
)

var fallbackGPUMu sync.Mutex

func AcquireGPULock(ctx context.Context) (func(), error) {
	fallbackGPUMu.Lock()
	var once sync.Once
	return func() {
		once.Do(func() {
			fallbackGPUMu.Unlock()
		})
	}, nil
}

package chain

import (
	"context"
	"time"
)

// ColdStartDelays are the waits between cold-start attempts: 1 s, 2 s, 4 s,
// 8 s, so at most 5 attempts. The first mainnet RPC call after a start can
// take ~6 s, past CallTimeout.
var ColdStartDelays = []time.Duration{1 * time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second}

// RetryColdStart runs fn until it succeeds, waiting ColdStartDelays between
// attempts (at most len(ColdStartDelays)+1 attempts). It returns the last
// error, or ctx's error if ctx ends while waiting.
func RetryColdStart(ctx context.Context, fn func(ctx context.Context) error) error {
	var err error
	for i := 0; ; i++ {
		if err = fn(ctx); err == nil {
			return nil
		}
		if i >= len(ColdStartDelays) {
			return err
		}
		t := time.NewTimer(ColdStartDelays[i])
		select {
		case <-ctx.Done():
			t.Stop()
			return ctx.Err()
		case <-t.C:
		}
	}
}

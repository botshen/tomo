package room

import (
	"context"
	"errors"
	"time"
)

const (
	stepIdle  = 5 * time.Minute
	stepLimit = 30 * time.Minute
)

var (
	errStepIdle  = errors.New("模型连续 5 分钟没有新输出或工具活动，已暂停本次执行。可带着已有进度继续。")
	errStepLimit = errors.New("单次执行已达到 30 分钟上限。可带着已有进度继续，或缩小任务范围。")
)

// A long review can spend many minutes reading files and reasoning. Count
// inactivity separately from the hard limit. Only the timer's owner resets it.
// A buffered pulse coalesces output bursts without blocking the stream.
func stepContext(parent context.Context, idle, limit time.Duration) (context.Context, func(), func()) {
	deadline, stop := context.WithTimeoutCause(parent, limit, errStepLimit)
	ctx, cancel := context.WithCancelCause(deadline)
	pulse := make(chan struct{}, 1)
	go func() {
		timer := time.NewTimer(idle)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-pulse:
				timer.Reset(idle)
			case <-timer.C:
				cancel(errStepIdle)
				return
			}
		}
	}()
	return ctx, func() {
		select {
		case pulse <- struct{}{}:
		default:
		}
	}, func() { cancel(nil); stop() }
}

package makemkv

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"time"
)

const commandDateOverrideWindow = 10 * time.Second
const systemDateLayout = "2006-01-02 15:04:05"

type dateOverrideCoordinator struct {
	mu          sync.Mutex
	activeCount int
	rolledBack  bool
	realBase    time.Time
	gen         uint64
}

var globalDateOverrideCoord = &dateOverrideCoordinator{}

// RealNow returns the true wall-clock time using Go's monotonic clock baseline
// while a host date override rollback is active, or time.Now() otherwise.
func RealNow() time.Time {
	globalDateOverrideCoord.mu.Lock()
	defer globalDateOverrideCoord.mu.Unlock()
	if globalDateOverrideCoord.rolledBack {
		return globalDateOverrideCoord.realBase.Add(time.Since(globalDateOverrideCoord.realBase))
	}
	return time.Now()
}

type CommandDateOverride struct {
	expireDate     *time.Time
	now            func() time.Time
	since          func(time.Time) time.Duration
	after          func(time.Duration) <-chan time.Time
	setSystemDate  func(context.Context, time.Time) error
	restoreTimeout time.Duration
	coord          *dateOverrideCoordinator
}

func NewCommandDateOverride(expireDate *time.Time) CommandDateOverride {
	return CommandDateOverride{
		expireDate:     expireDate,
		now:            time.Now,
		since:          time.Since,
		after:          time.After,
		setSystemDate:  setSystemDate,
		restoreTimeout: 5 * time.Second,
		coord:          globalDateOverrideCoord,
	}
}

func (o CommandDateOverride) ensureIsolatedCoord() CommandDateOverride {
	if o.coord == nil || o.coord == globalDateOverrideCoord {
		o.coord = &dateOverrideCoordinator{}
	}
	return o
}

func (o CommandDateOverride) WithNow(now func() time.Time) CommandDateOverride {
	o = o.ensureIsolatedCoord()
	o.now = now
	return o
}

func (o CommandDateOverride) WithSince(since func(time.Time) time.Duration) CommandDateOverride {
	o.since = since
	return o
}

func (o CommandDateOverride) WithAfter(after func(time.Duration) <-chan time.Time) CommandDateOverride {
	o.after = after
	return o
}

func (o CommandDateOverride) WithSetSystemDate(setter func(context.Context, time.Time) error) CommandDateOverride {
	o = o.ensureIsolatedCoord()
	o.setSystemDate = setter
	return o
}

func (o CommandDateOverride) IsConfigured() bool {
	return o.expireDate != nil || o.now != nil || o.since != nil || o.after != nil || o.setSystemDate != nil || o.restoreTimeout != 0
}

// ExpireDate returns the configured expiration date, or nil when disabled.
func (o CommandDateOverride) ExpireDate() *time.Time {
	return o.expireDate
}

func RunWithCommandDateOverride[T any](o CommandDateOverride, ctx context.Context, run func(context.Context) (T, error)) (T, error) {
	restore := o.begin(ctx)
	result, err := run(ctx)
	if restore != nil {
		restore()
	}
	return result, err
}

func (o CommandDateOverride) begin(ctx context.Context) func() {
	if o.expireDate == nil {
		return nil
	}

	coord := o.coord
	if coord == nil {
		coord = globalDateOverrideCoord
	}
	nowFn := o.now
	if nowFn == nil {
		nowFn = time.Now
	}
	setDate := o.setSystemDate
	if setDate == nil {
		setDate = setSystemDate
	}
	sinceFn := o.since
	if sinceFn == nil {
		sinceFn = time.Since
	}
	afterFn := o.after
	if afterFn == nil {
		afterFn = time.After
	}

	coord.mu.Lock()
	if !coord.rolledBack {
		current := nowFn()
		if !isDateAfter(current, *o.expireDate) {
			coord.mu.Unlock()
			return nil
		}
		rollbackTarget := combineDateAndClock(o.expireDate.AddDate(0, -1, 0), current)
		if err := setDate(ctx, rollbackTarget); err != nil {
			coord.mu.Unlock()
			return nil
		}
		coord.rolledBack = true
		coord.realBase = current
	}
	coord.activeCount++
	coord.gen++
	myGen := coord.gen
	coord.mu.Unlock()

	restoreLocked := func() {
		if !coord.rolledBack {
			return
		}
		realNow := coord.realBase.Add(sinceFn(coord.realBase))
		restoreCtx := context.Background()
		if o.restoreTimeout > 0 {
			var cancel context.CancelFunc
			restoreCtx, cancel = context.WithTimeout(context.Background(), o.restoreTimeout)
			defer cancel()
		}
		_ = setDate(restoreCtx, combineDateAndClock(realNow, realNow))
		coord.rolledBack = false
	}

	done := make(chan struct{})
	var once sync.Once
	restore := func() {
		once.Do(func() {
			close(done)
			coord.mu.Lock()
			if coord.activeCount > 0 {
				coord.activeCount--
			}
			if coord.activeCount == 0 {
				restoreLocked()
			}
			coord.mu.Unlock()
		})
	}

	go func() {
		select {
		case <-afterFn(commandDateOverrideWindow):
			coord.mu.Lock()
			if coord.gen == myGen {
				restoreLocked()
			}
			coord.mu.Unlock()
		case <-done:
		}
	}()

	return restore
}

func isDateAfter(left, right time.Time) bool {
	leftDate := time.Date(left.Year(), left.Month(), left.Day(), 0, 0, 0, 0, left.Location())
	rightDate := time.Date(right.Year(), right.Month(), right.Day(), 0, 0, 0, 0, right.Location())
	return leftDate.After(rightDate)
}

func combineDateAndClock(dateValue, clockValue time.Time) time.Time {
	return time.Date(
		dateValue.Year(),
		dateValue.Month(),
		dateValue.Day(),
		clockValue.Hour(),
		clockValue.Minute(),
		clockValue.Second(),
		0,
		clockValue.Location(),
	)
}

func setSystemDate(ctx context.Context, target time.Time) error {
	cmd := exec.CommandContext(ctx, "date", "-s", target.Format(systemDateLayout))
	cmd.Env = SanitizeProcessEnv(os.Environ())
	return cmd.Run()
}

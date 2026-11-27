package shop

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
)

const (
	defaultLockTTL        = 5 * time.Second
	redisLockRetryBackoff = 10 * time.Millisecond
)

var (
	// ErrInvalidLockKey indicates that an empty lock key was passed to Locker.
	ErrInvalidLockKey = errors.New("shop lock key is required")

	// ErrLockBusy indicates that the distributed lock could not be acquired
	// before the caller's context expired.
	ErrLockBusy = errors.New("shop lock busy")
)

// Locker serializes concurrent mutations on the same user or order scope.
type Locker interface {
	// Lock acquires an exclusive lease for key up to ttl and returns an
	// idempotent unlock function that safely releases the lease.
	Lock(ctx context.Context, key string, ttl time.Duration) (unlock func(), err error)
}

// MemoryLocker implements Locker in-process with per-key FIFO channels that
// honor context cancellation.
type MemoryLocker struct {
	mu    sync.Mutex
	locks map[string]chan struct{}
}

// NewMemoryLocker creates an in-process per-key Locker for single-node runs
// and unit tests.
func NewMemoryLocker() *MemoryLocker {
	return &MemoryLocker{
		locks: make(map[string]chan struct{}),
	}
}

// Lock acquires the per-key channel semaphore or returns ctx.Err() if canceled.
func (l *MemoryLocker) Lock(ctx context.Context, key string, _ time.Duration) (func(), error) {
	if key == "" {
		return nil, ErrInvalidLockKey
	}
	ch := l.channelFor(key)
	select {
	case ch <- struct{}{}:
		var once sync.Once
		return func() {
			once.Do(func() {
				<-ch
			})
		}, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: %v", ErrLockBusy, ctx.Err())
	}
}

func (l *MemoryLocker) channelFor(key string) chan struct{} {
	l.mu.Lock()
	defer l.mu.Unlock()
	ch, ok := l.locks[key]
	if !ok {
		ch = make(chan struct{}, 1)
		l.locks[key] = ch
	}
	return ch
}

// redisUnlockScript atomically compares the lock token before deleting the key
// so an expired holder can never delete another holder's lock.
var redisUnlockScript = redis.NewScript(`
if redis.call("GET", KEYS[1]) == ARGV[1] then
	return redis.call("DEL", KEYS[1])
end
return 0
`)

// RedisLocker implements Locker using Redis SET NX PX with random ownership
// tokens and Lua compare-and-delete release.
type RedisLocker struct {
	client *redis.Client
}

// NewRedisLocker creates a distributed Locker backed by Redis.
func NewRedisLocker(client *redis.Client) *RedisLocker {
	return &RedisLocker{client: client}
}

// Lock acquires a Redis lease via SET NX PX and returns an unlock function
// backed by Lua token verification.
func (l *RedisLocker) Lock(ctx context.Context, key string, ttl time.Duration) (func(), error) {
	if l.client == nil {
		return nil, errors.New("redis locker client is nil")
	}
	if key == "" {
		return nil, ErrInvalidLockKey
	}
	if ttl <= 0 {
		ttl = defaultLockTTL
	}

	token, err := randomLockToken()
	if err != nil {
		return nil, fmt.Errorf("generate lock token: %w", err)
	}

	for {
		acquired, setErr := l.client.SetNX(ctx, key, token, ttl).Result()
		if setErr != nil {
			return nil, fmt.Errorf("redis setnx %s: %w", key, setErr)
		}
		if acquired {
			var once sync.Once
			return func() {
				once.Do(func() {
					relCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
					defer cancel()
					_ = redisUnlockScript.Run(relCtx, l.client, []string{key}, token).Err()
				})
			}, nil
		}

		timer := time.NewTimer(redisLockRetryBackoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, fmt.Errorf("%w: %v", ErrLockBusy, ctx.Err())
		case <-timer.C:
		}
	}
}

func randomLockToken() (string, error) {
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw[:]), nil
}

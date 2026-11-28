package redis

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	goredis "github.com/redis/go-redis/v9"

	appidentity "github.com/bergsantana/encomendo/backend/internal/app/identity"
	"github.com/bergsantana/encomendo/backend/internal/domain/shared"
)

// oneTimeKeyPrefix starts every one-time token key: g:ott:{purpose}:{hash
// in hex}. The keys are global, like the denylist's: a nonce or a
// googleLink is used before any store is known, and holds no store data.
const oneTimeKeyPrefix = "g:ott:"

// oneTimeTimeout bounds each call, so a hung Redis fails a Google sign-in
// quickly instead of holding it for the socket timeout.
const oneTimeTimeout = 2 * time.Second

// OneTimeTokens holds the single-use values of client sign-in, the Google
// nonce and the googleLink, under the hash of the secret the server drew
// (ADR 0033). It implements appidentity.OneTimeTokens. Unlike the cache and
// the rate limiter it fails closed: a value that can't be stored fails the
// request, and one that can't be taken is never taken for granted, so a
// Redis outage refuses Google sign-in instead of letting a nonce serve
// twice (ADR 0021 covers only limits and caches).
type OneTimeTokens struct {
	rdb *goredis.Client
}

var _ appidentity.OneTimeTokens = (*OneTimeTokens)(nil)

// NewOneTimeTokens returns the store on c.
func NewOneTimeTokens(c *Client) *OneTimeTokens { return &OneTimeTokens{rdb: c.rdb} }

// oneTimeKey is the key of (purpose, hash). Only the known purposes make a
// key, so every key has one of the forms this file writes.
func oneTimeKey(purpose appidentity.OneTimePurpose, hash shared.SecretHash) (string, error) {
	switch purpose {
	case appidentity.PurposeGoogleNonce, appidentity.PurposeGoogleLink:
	default:
		return "", fmt.Errorf("redis: unknown one-time purpose %q", purpose)
	}
	return oneTimeKeyPrefix + string(purpose) + ":" + hex.EncodeToString(hash[:]), nil
}

// Put stores value under (purpose, hash) for ttl, replacing an earlier one.
// It returns an error for a ttl not over zero or an unknown purpose, and
// one matching shared.ErrUnavailable when Redis fails.
func (o *OneTimeTokens) Put(ctx context.Context, purpose appidentity.OneTimePurpose, hash shared.SecretHash, value string, ttl time.Duration) error {
	if ttl <= 0 {
		return errors.New("redis: a one-time token needs a ttl over zero")
	}
	key, err := oneTimeKey(purpose, hash)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, oneTimeTimeout)
	defer cancel()
	if err := o.rdb.Set(ctx, key, value, ttl).Err(); err != nil {
		return fmt.Errorf("store one-time token: %w: %w", shared.ErrUnavailable, err)
	}
	return nil
}

// Take returns the value under (purpose, hash) and deletes it in one
// command (GETDEL), so of concurrent Takes one at most gets it. Redis
// expires a key at its ttl, so an expired value is simply gone. It returns
// shared.ErrNotFound when there is none, and an error matching
// shared.ErrUnavailable, never ErrNotFound and never a value, when Redis
// fails.
func (o *OneTimeTokens) Take(ctx context.Context, purpose appidentity.OneTimePurpose, hash shared.SecretHash) (string, error) {
	key, err := oneTimeKey(purpose, hash)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, oneTimeTimeout)
	defer cancel()
	v, err := o.rdb.GetDel(ctx, key).Result()
	if errors.Is(err, goredis.Nil) {
		return "", shared.ErrNotFound
	}
	if err != nil {
		return "", fmt.Errorf("take one-time token: %w: %w", shared.ErrUnavailable, err)
	}
	return v, nil
}

package session

import (
	"context"
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/valkey-io/valkey-go"
)

const (
	keyPrefix    = "swellfin:session:"
	storeTimeout = 3 * time.Second
)

type ValkeyStore struct {
	client valkey.Client
}

var _ scs.CtxStore = (*ValkeyStore)(nil)

func NewValkeyStore(client valkey.Client) *ValkeyStore {
	return &ValkeyStore{
		client: client,
	}
}

func sessionKey(token string) string {
	hash := sha256.Sum256([]byte(token))

	return fmt.Sprintf("%s%x", keyPrefix, hash)
}

func (s *ValkeyStore) Find(
	token string,
) ([]byte, bool, error) {
	return s.FindCtx(context.Background(), token)
}

func (s *ValkeyStore) Commit(
	token string,
	data []byte,
	expiry time.Time,
) error {
	return s.CommitCtx(
		context.Background(),
		token,
		data,
		expiry,
	)
}

func (s *ValkeyStore) Delete(token string) error {
	return s.DeleteCtx(context.Background(), token)
}

func (s *ValkeyStore) FindCtx(
	ctx context.Context,
	token string,
) ([]byte, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()

	result, err := s.client.Do(
		ctx,
		s.client.B().
			Get().
			Key(sessionKey(token)).
			Build(),
	).ToString()

	if valkey.IsValkeyNil(err) {
		return nil, false, nil
	}

	if err != nil {
		return nil, false, err
	}

	return []byte(result), true, nil
}

func (s *ValkeyStore) CommitCtx(
	ctx context.Context,
	token string,
	data []byte,
	expiry time.Time,
) error {
	ttl := time.Until(expiry)

	if ttl.Milliseconds() <= 0 {
		return s.DeleteCtx(ctx, token)
	}

	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()

	return s.client.Do(
		ctx,
		s.client.B().
			Set().
			Key(sessionKey(token)).
			Value(string(data)).
			Px(ttl).
			Build(),
	).Error()
}

func (s *ValkeyStore) DeleteCtx(
	ctx context.Context,
	token string,
) error {
	ctx, cancel := context.WithTimeout(ctx, storeTimeout)
	defer cancel()

	return s.client.Do(
		ctx,
		s.client.B().
			Del().
			Key(sessionKey(token)).
			Build(),
	).Error()
}

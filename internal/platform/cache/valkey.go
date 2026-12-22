package cache

import (
	"context"

	"github.com/valkey-io/valkey-go"
)

type Store struct {
	Client valkey.Client
}

func Open(ctx context.Context, address string) (*Store, error) {
	options, err := valkey.ParseURL(address)
	if err != nil {
		return nil, err
	}

	client, err := valkey.NewClient(options)
	if err != nil {
		return nil, err
	}

	store := &Store{Client: client}

	if err := store.Ping(ctx); err != nil {
		client.Close()
		return nil, err
	}

	return store, nil
}

func (s *Store) Ping(ctx context.Context) error {
	return s.Client.Do(ctx, s.Client.B().Ping().Build()).Error()
}

func (s *Store) Close() {
	s.Client.Close()
}

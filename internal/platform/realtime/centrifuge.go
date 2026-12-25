package realtime

import (
	"context"
	"net/http"

	"github.com/centrifugal/centrifuge"
)

const websocketMessageSizeLimit = 128 * 1024

type Service struct {
	node  *centrifuge.Node
	shard *centrifuge.RedisShard
}

func Start(
	address string,
	register func(*centrifuge.Node),
) (*Service, error) {
	node, err := centrifuge.New(centrifuge.Config{})
	if err != nil {
		return nil, err
	}

	shard, err := centrifuge.NewRedisShard(
		node,
		centrifuge.RedisShardConfig{
			Address: address,
		},
	)
	if err != nil {
		return nil, err
	}

	broker, err := centrifuge.NewRedisBroker(
		node,
		centrifuge.RedisBrokerConfig{
			Prefix: "swellfin:realtime",
			Shards: []*centrifuge.RedisShard{shard},
		},
	)
	if err != nil {
		shard.Close()
		return nil, err
	}

	node.SetBroker(broker)

	register(node)

	if err := node.Run(); err != nil {
		shard.Close()
		return nil, err
	}

	return &Service{
		node:  node,
		shard: shard,
	}, nil
}

func (s *Service) Handler() http.Handler {
	return centrifuge.NewWebsocketHandler(
		s.node,
		centrifuge.WebsocketConfig{
			MessageSizeLimit: websocketMessageSizeLimit,
			Compression:      false,
		},
	)
}

func (s *Service) Close(ctx context.Context) error {
	defer s.shard.Close()

	return s.node.Shutdown(ctx)
}

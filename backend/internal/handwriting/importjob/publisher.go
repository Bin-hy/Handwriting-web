package importjob

import (
	"context"
	"encoding/json"

	goredis "github.com/redis/go-redis/v9"

	"handwriting/web/backend/internal/handwriting/domain"
)

type StreamPublisher struct {
	rdb    *goredis.Client
	stream string
}

func NewPublisher(rdb *goredis.Client, stream string) *StreamPublisher {
	return &StreamPublisher{rdb: rdb, stream: stream}
}

func (p *StreamPublisher) Publish(ctx context.Context, msg domain.ImportJobMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return p.rdb.XAdd(ctx, &goredis.XAddArgs{Stream: p.stream, Values: map[string]any{"data": string(data)}}).Err()
}

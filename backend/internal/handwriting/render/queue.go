package render

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"handwriting/web/backend/internal/handwriting/domain"
)

type Publisher struct {
	rdb    *goredis.Client
	stream string
}

func NewPublisher(rdb *goredis.Client, stream string) *Publisher {
	return &Publisher{rdb: rdb, stream: stream}
}

func (p *Publisher) Publish(ctx context.Context, msg domain.RenderJobMessage) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	return p.rdb.XAdd(ctx, &goredis.XAddArgs{Stream: p.stream, Values: map[string]any{"data": string(data)}}).Err()
}

type ResultConsumer struct {
	rdb      *goredis.Client
	stream   string
	group    string
	consumer string
	log      *slog.Logger
	handler  func(context.Context, domain.RenderResult) error
}

func NewResultConsumer(rdb *goredis.Client, stream, group, consumer string, log *slog.Logger, handler func(context.Context, domain.RenderResult) error) *ResultConsumer {
	return &ResultConsumer{rdb: rdb, stream: stream, group: group, consumer: consumer, log: log, handler: handler}
}

func (c *ResultConsumer) Run(ctx context.Context) error {
	if err := c.rdb.XGroupCreateMkStream(ctx, c.stream, c.group, "0").Err(); err != nil && !strings.Contains(err.Error(), "BUSYGROUP") {
		return err
	}
	go c.claimLoop(ctx)

	for {
		if ctx.Err() != nil {
			return nil
		}
		streams, err := c.rdb.XReadGroup(ctx, &goredis.XReadGroupArgs{
			Group: c.group, Consumer: c.consumer,
			Streams: []string{c.stream, ">"}, Count: 10, Block: 5 * time.Second,
		}).Result()
		if errors.Is(err, goredis.Nil) {
			continue
		}
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			c.log.Error("read render results", "error", err)
			time.Sleep(time.Second)
			continue
		}
		for _, stream := range streams {
			for _, msg := range stream.Messages {
				c.process(ctx, msg)
			}
		}
	}
}

func (c *ResultConsumer) claimLoop(ctx context.Context) {
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			msgs, _, err := c.rdb.XAutoClaim(ctx, &goredis.XAutoClaimArgs{
				Stream: c.stream, Group: c.group, Consumer: c.consumer,
				MinIdle: 30 * time.Second, Start: "0-0", Count: 10,
			}).Result()
			if err != nil {
				if ctx.Err() == nil {
					c.log.Error("claim render results", "error", err)
				}
				continue
			}
			for _, msg := range msgs {
				c.process(ctx, msg)
			}
		}
	}
}

func (c *ResultConsumer) process(ctx context.Context, msg goredis.XMessage) {
	raw, ok := msg.Values["data"].(string)
	if !ok {
		c.log.Error("render result missing data", "message_id", msg.ID)
		_ = c.rdb.XAck(ctx, c.stream, c.group, msg.ID).Err()
		return
	}
	var result domain.RenderResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		c.log.Error("render result invalid json", "message_id", msg.ID, "error", err)
		_ = c.rdb.XAck(ctx, c.stream, c.group, msg.ID).Err()
		return
	}
	if err := c.handler(ctx, result); err != nil {
		c.log.Error("handle render result", "job_id", result.JobID, "error", err)
		return
	}
	if err := c.rdb.XAck(ctx, c.stream, c.group, msg.ID).Err(); err != nil {
		c.log.Error("ack render result", "message_id", msg.ID, "error", err)
	}
}

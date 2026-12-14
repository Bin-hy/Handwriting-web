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

type streamConsumer struct {
	rdb      *goredis.Client
	stream   string
	group    string
	consumer string
	label    string
	log      *slog.Logger
	handle   func(context.Context, goredis.XMessage) error
}

func (c *streamConsumer) run(ctx context.Context) error {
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
			c.log.Error("read "+c.label, "error", err)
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

func (c *streamConsumer) claimLoop(ctx context.Context) {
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
					c.log.Error("claim "+c.label, "error", err)
				}
				continue
			}
			for _, msg := range msgs {
				c.process(ctx, msg)
			}
		}
	}
}

func (c *streamConsumer) process(ctx context.Context, msg goredis.XMessage) {
	if _, ok := msg.Values["data"].(string); !ok {
		c.log.Error(c.label+" missing data", "message_id", msg.ID)
		_ = c.rdb.XAck(ctx, c.stream, c.group, msg.ID).Err()
		return
	}
	if err := c.handle(ctx, msg); err != nil {
		c.log.Error("handle "+c.label, "message_id", msg.ID, "error", err)
		return
	}
	if err := c.rdb.XAck(ctx, c.stream, c.group, msg.ID).Err(); err != nil {
		c.log.Error("ack "+c.label, "message_id", msg.ID, "error", err)
	}
}

func decodeMessage[T any](log *slog.Logger, label string, msg goredis.XMessage, dst *T) error {
	raw, _ := msg.Values["data"].(string)
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		log.Error(label+" invalid json", "message_id", msg.ID, "error", err)
		return err
	}
	return nil
}

type ResultConsumer struct {
	inner *streamConsumer
	log   *slog.Logger
}

func NewResultConsumer(rdb *goredis.Client, stream, group, consumer string, log *slog.Logger, handler func(context.Context, domain.RenderResult) error) *ResultConsumer {
	c := &ResultConsumer{
		inner: &streamConsumer{rdb: rdb, stream: stream, group: group, consumer: consumer, label: "render results", log: log},
		log:   log,
	}
	c.inner.handle = func(ctx context.Context, msg goredis.XMessage) error {
		var result domain.RenderResult
		if err := decodeMessage(c.log, "render result", msg, &result); err != nil {
			return nil
		}
		return handler(ctx, result)
	}
	return c
}

func (c *ResultConsumer) Run(ctx context.Context) error {
	return c.inner.run(ctx)
}

type ImportResultConsumer struct {
	inner *streamConsumer
	log   *slog.Logger
}

func NewImportResultConsumer(rdb *goredis.Client, stream, group, consumer string, log *slog.Logger, handler func(context.Context, domain.ImportResult) error) *ImportResultConsumer {
	c := &ImportResultConsumer{
		inner: &streamConsumer{rdb: rdb, stream: stream, group: group, consumer: consumer, label: "import results", log: log},
		log:   log,
	}
	c.inner.handle = func(ctx context.Context, msg goredis.XMessage) error {
		var result domain.ImportResult
		if err := decodeMessage(c.log, "import result", msg, &result); err != nil {
			return nil
		}
		return handler(ctx, result)
	}
	return c
}

func (c *ImportResultConsumer) Run(ctx context.Context) error {
	return c.inner.run(ctx)
}

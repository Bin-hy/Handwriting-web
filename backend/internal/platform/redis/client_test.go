package redis

import (
	"context"
	"testing"
	"time"
)

func TestOpenUnreachable(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	if _, err := Open(ctx, "127.0.0.1:1", "", 0); err == nil {
		t.Fatal("expected error for unreachable redis")
	}
}

package mysql

import (
	"context"
	"testing"
	"time"
)

func TestOpenInvalidDSN(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	if _, err := Open(ctx, "not-a-valid-dsn"); err == nil {
		t.Fatal("expected error for invalid DSN")
	}
}

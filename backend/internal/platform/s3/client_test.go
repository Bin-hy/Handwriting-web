package s3

import "testing"

func TestOpenRejectsEmptyEndpoint(t *testing.T) {
	if _, err := Open("", "access", "secret", "bucket", false); err == nil {
		t.Fatal("expected error for empty endpoint")
	}
}

func TestOpenValid(t *testing.T) {
	c, err := Open("127.0.0.1:9000", "access", "secret", "bucket", false)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if c == nil || c.bucket != "bucket" {
		t.Fatalf("unexpected client: %+v", c)
	}
}

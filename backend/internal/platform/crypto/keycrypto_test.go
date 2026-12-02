package crypto

import (
	"bytes"
	"testing"
)

func TestHashDeterministicAndPepperSensitive(t *testing.T) {
	h1 := NewHasher("pepper-a")
	h2 := NewHasher("pepper-b")

	a := h1.Hash("HW7K2M9F3A2B4C1D5E")
	b := h1.Hash("HW7K2M9F3A2B4C1D5E")
	if !bytes.Equal(a, b) {
		t.Fatal("hash is not deterministic")
	}
	if bytes.Equal(a, h2.Hash("HW7K2M9F3A2B4C1D5E")) {
		t.Fatal("different peppers produced the same hash")
	}
	if bytes.Equal(a, h1.Hash("HW7K2M9F3A2B4C1D5F")) {
		t.Fatal("different keys produced the same hash")
	}
	if len(a) != 32 {
		t.Fatalf("hash length = %d, want 32", len(a))
	}
}

func TestCipherRoundtripAndTamper(t *testing.T) {
	c, err := NewCipher(bytes.Repeat([]byte{7}, 32), 3)
	if err != nil {
		t.Fatal(err)
	}
	if c.Version() != 3 {
		t.Fatalf("version = %d, want 3", c.Version())
	}
	aad := KeyAAD("prod", "keyid")
	ct, err := c.Encrypt([]byte("HW7K2M9F3A2B4C1D5E"), aad)
	if err != nil {
		t.Fatal(err)
	}
	pt, err := c.Decrypt(ct, aad)
	if err != nil {
		t.Fatal(err)
	}
	if string(pt) != "HW7K2M9F3A2B4C1D5E" {
		t.Fatalf("plaintext = %q", pt)
	}

	ct2, err := c.Encrypt([]byte("HW7K2M9F3A2B4C1D5E"), aad)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(ct, ct2) {
		t.Fatal("encryptions should use random nonces")
	}

	tampered := append([]byte(nil), ct...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := c.Decrypt(tampered, aad); err == nil {
		t.Fatal("tampered ciphertext should fail")
	}
	if _, err := c.Decrypt(ct, KeyAAD("prod", "other")); err == nil {
		t.Fatal("wrong AAD should fail")
	}
}

func TestNewCipherRejectsBadKey(t *testing.T) {
	if _, err := NewCipher(make([]byte, 16), 1); err == nil {
		t.Fatal("expected error for short key")
	}
	if _, err := NewCipher(make([]byte, 32), 0); err == nil {
		t.Fatal("expected error for zero version")
	}
}

package domain

import (
	"errors"
	"testing"
)

func TestGenerateAndValidate(t *testing.T) {
	k, err := Generate("HW")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	if len(k.Normalized) != 18 {
		t.Fatalf("normalized length = %d, want 18", len(k.Normalized))
	}
	if err := Validate(k.Normalized, "HW"); err != nil {
		t.Fatalf("validate generated: %v", err)
	}
	if k.Plaintext[:2] != "HW" || len(k.Last4) != 4 {
		t.Fatalf("display fields wrong: %+v", k)
	}
	parsed, err := Parse(k.Plaintext, "HW")
	if err != nil {
		t.Fatalf("parse formatted: %v", err)
	}
	if parsed.Normalized != k.Normalized {
		t.Fatalf("roundtrip mismatch: %q != %q", parsed.Normalized, k.Normalized)
	}
}

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"hw-7k2m-9f3a-2b4c-1d5e":   "HW7K2M9F3A2B4C1D5E",
		" hw 7k2m 9f3a 2b4c 1d5e ": "HW7K2M9F3A2B4C1D5E",
		"HW-71L2-0000-0000-0000":   "HW7112000000000000",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Fatalf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestValidateRejectsBadInput(t *testing.T) {
	k, err := Generate("HW")
	if err != nil {
		t.Fatal(err)
	}

	if err := Validate(k.Normalized, "AB"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("wrong prefix error = %v", err)
	}
	if err := Validate(k.Normalized[:len(k.Normalized)-1], "HW"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("short key error = %v", err)
	}

	invalidChar := k.Normalized[:len(k.Normalized)-1] + "U"
	if err := Validate(invalidChar, "HW"); !errors.Is(err, ErrInvalidKey) {
		t.Fatalf("invalid char error = %v", err)
	}

	last := k.Normalized[len(k.Normalized)-1]
	replacement := byte('0')
	if last == replacement {
		replacement = '1'
	}
	badCheck := k.Normalized[:len(k.Normalized)-1] + string(replacement)
	if err := Validate(badCheck, "HW"); !errors.Is(err, ErrChecksum) {
		t.Fatalf("checksum error = %v", err)
	}
}

func TestGenerateUnique(t *testing.T) {
	seen := make(map[string]struct{}, 10000)
	for i := 0; i < 10000; i++ {
		k, err := Generate("HW")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := seen[k.Normalized]; ok {
			t.Fatalf("duplicate key at %d: %s", i, k.Normalized)
		}
		seen[k.Normalized] = struct{}{}
	}
}

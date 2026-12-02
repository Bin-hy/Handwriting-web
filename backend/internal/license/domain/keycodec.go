package domain

import (
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
)

const (
	alphabet = "0123456789ABCDEFGHJKMNPQRSTVWXYZ"
	dataLen  = 15
	keyLen   = 16
)

var (
	ErrInvalidKey    = errors.New("invalid key format")
	ErrInvalidPrefix = errors.New("invalid key prefix")
	ErrChecksum      = errors.New("invalid key checksum")
)

// Key is a normalized license key with display helpers.
type Key struct {
	Plaintext  string
	Normalized string
	Prefix     string
	Last4      string
}

func ValidatePrefix(prefix string) error {
	if len(prefix) < 2 || len(prefix) > 4 {
		return fmt.Errorf("%w: length must be 2-4", ErrInvalidPrefix)
	}
	for _, r := range prefix {
		if !strings.ContainsRune(alphabet, r) {
			return fmt.Errorf("%w: character %q not allowed", ErrInvalidPrefix, r)
		}
	}
	return nil
}

// Generate creates a new key for the product prefix.
func Generate(prefix string) (Key, error) {
	if err := ValidatePrefix(prefix); err != nil {
		return Key{}, err
	}
	buf := make([]byte, dataLen)
	if _, err := rand.Read(buf); err != nil {
		return Key{}, fmt.Errorf("generate key: %w", err)
	}
	data := make([]byte, dataLen)
	for i, b := range buf {
		data[i] = alphabet[int(b)%len(alphabet)]
	}
	check := checksumChar(string(data))
	compact := string(data) + string(check)
	normalized := prefix + compact
	return Key{
		Plaintext:  Format(normalized, len(prefix)),
		Normalized: normalized,
		Prefix:     normalized[:len(prefix)+4],
		Last4:      normalized[len(normalized)-4:],
	}, nil
}

// Normalize uppercases, removes separators and maps ambiguous Crockford characters.
func Normalize(raw string) string {
	var b strings.Builder
	for _, r := range strings.ToUpper(strings.TrimSpace(raw)) {
		switch r {
		case '-', ' ', '\t', '\n', '\r':
			continue
		case 'I', 'L':
			b.WriteRune('1')
		case 'O':
			b.WriteRune('0')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Validate checks prefix, alphabet, length and checksum.
func Validate(normalized, prefix string) error {
	if err := ValidatePrefix(prefix); err != nil {
		return err
	}
	if !strings.HasPrefix(normalized, prefix) {
		return ErrInvalidKey
	}
	if len(normalized) != len(prefix)+keyLen {
		return ErrInvalidKey
	}
	for _, r := range normalized {
		if !strings.ContainsRune(alphabet, r) {
			return ErrInvalidKey
		}
	}
	data := normalized[len(prefix) : len(prefix)+dataLen]
	want := checksumChar(data)
	if normalized[len(normalized)-1] != want {
		return ErrChecksum
	}
	return nil
}

// Parse normalizes and validates a user-entered key.
func Parse(raw, prefix string) (Key, error) {
	normalized := Normalize(raw)
	if err := Validate(normalized, prefix); err != nil {
		return Key{}, err
	}
	return Key{
		Plaintext:  Format(normalized, len(prefix)),
		Normalized: normalized,
		Prefix:     normalized[:len(prefix)+4],
		Last4:      normalized[len(normalized)-4:],
	}, nil
}

// Format groups the 16-character body into four groups of four.
func Format(normalized string, prefixLen int) string {
	if len(normalized) <= prefixLen {
		return normalized
	}
	body := normalized[prefixLen:]
	var groups []string
	for i := 0; i < len(body); i += 4 {
		end := i + 4
		if end > len(body) {
			end = len(body)
		}
		groups = append(groups, body[i:end])
	}
	return normalized[:prefixLen] + "-" + strings.Join(groups, "-")
}

func checksumChar(data string) byte {
	var sum int
	for i, r := range data {
		idx := strings.IndexRune(alphabet, r)
		if idx < 0 {
			idx = 0
		}
		sum += (i + 1) * idx
	}
	return alphabet[sum%len(alphabet)]
}

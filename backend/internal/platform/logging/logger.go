package logging

import (
	"log/slog"
	"os"
	"regexp"
	"strings"
)

var keyPattern = regexp.MustCompile(`\b([A-Za-z0-9]{2,6})(-[A-Za-z0-9]{4}){4}\b`)

// New returns a JSON logger tagged with the service name.
func New(service string) *slog.Logger {
	return slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{})).With("service", service)
}

// RedactKey masks license-key-shaped tokens while keeping the prefix and last group.
func RedactKey(text string) string {
	return keyPattern.ReplaceAllStringFunc(text, func(token string) string {
		parts := strings.Split(token, "-")
		if len(parts) != 5 {
			return token
		}
		return parts[0] + "-****-****-****-" + parts[4]
	})
}

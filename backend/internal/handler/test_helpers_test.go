package handler

import (
	"strings"

	"go.uber.org/zap"
)

// noopLogger returns a no-op zap logger for use in unit tests.
func noopLogger() *zap.Logger {
	return zap.NewNop()
}

// normalizeEmail trims whitespace and lowercases an email address.
// Mirrors the normalization done in RegisterHandler.Register.
func normalizeEmail(email string) string {
	return strings.TrimSpace(strings.ToLower(email))
}

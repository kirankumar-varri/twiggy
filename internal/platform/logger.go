package platform

import (
	"io"
	"log/slog"
	"regexp"
	"strings"
)

const redactedValue = "[REDACTED]"

var sensitiveKeys = map[string]bool{
	"token":         true,
	"access_token":  true,
	"refresh_token": true,
	"authorization": true,
	"password":      true,
	"password_hash": true,
	"secret":        true,
	"cookie":        true,
	"api_key":       true,
	"address":       true,
	"line1":         true,
	"delivery_addr": true,
}

var tokenValueRE = regexp.MustCompile(`\b(twg_(?:pat|ses|evl)_[A-Za-z0-9_-]+|Bearer\s+[A-Za-z0-9._-]+)`)

// NewLogger returns a JSON slog.Logger that redacts sensitive attribute keys and token substrings.
func NewLogger(w io.Writer, level slog.Level) *slog.Logger {
	opts := &slog.HandlerOptions{
		Level: level,
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			key := strings.ToLower(strings.TrimSpace(a.Key))
			if sensitiveKeys[key] {
				return slog.String(a.Key, redactedValue)
			}
			if a.Value.Kind() == slog.KindString {
				sanitised := RedactSecrets(a.Value.String())
				if sanitised != a.Value.String() {
					return slog.String(a.Key, sanitised)
				}
			}
			return a
		},
	}
	return slog.New(slog.NewJSONHandler(w, opts))
}

// RedactSecrets masks recognizable Twiggy bearer tokens in arbitrary text.
func RedactSecrets(s string) string {
	return tokenValueRE.ReplaceAllString(s, redactedValue)
}
